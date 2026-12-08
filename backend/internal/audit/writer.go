package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// Actions the asynchronous writer records.
const (
	ActionLoginSucceeded = "auth.login.succeeded"
	ActionLoginFailed    = "auth.login.failed"
	ActionLoginThrottled = "auth.login.throttled"
	ActionAccessDenied   = "rbac.access.denied"
)

const (
	// writerCapacity is how many events may wait to be written
	writerCapacity = 4096
	// lowPriorityLimit is as far as failures and refusals, which an attacker
	// can make by the thousand, may fill the queue: the rest is kept for
	// successful sign-ins and critical events
	lowPriorityLimit = writerCapacity * 3 / 4
	// Events are written in batches of up to writerBatchSize, at least every writerInterval
	writerBatchSize = 128
	writerInterval  = 250 * time.Millisecond
	// writerTimeout bounds one institution's batch insert
	writerTimeout = 5 * time.Second
	// dropReportInterval is how often dropped events are logged, at most
	dropReportInterval = 30 * time.Second

	// Whether an institution exists is remembered for a while, so a flood of
	// sign-ins to one costs a single lookup
	institutionCacheSize  = 10_000
	knownInstitutionTTL   = 10 * time.Minute
	unknownInstitutionTTL = time.Minute
	institutionLookupWait = 2 * time.Second
)

// queued is an event ready to be written, its payloads already encoded on
// the recording goroutine.
type queued struct {
	ev       Event
	changes  string
	metadata string
}

type institutionEntry struct {
	exists  bool
	expires time.Time
}

// WriterStats counts what an AsyncWriter has done with the events given to it.
type WriterStats struct {
	// Written were committed
	Written int64
	// Dropped were refused because the queue was full or the writer closed
	Dropped int64
	// Failed could not be inserted
	Failed int64
}

// AsyncWriter records security telemetry (sign-ins and refused requests)
// without ever blocking the request that reports it: Record queues the
// event, and one goroutine writes the queue in batches, one transaction per
// institution, so row-level security holds for every row. When the queue is
// full, events are dropped and counted (logged every dropReportInterval);
// failures and refusals give way first.
//
// It implements auth.LoginAuditor and httpx.PolicyAuditor. Close it on
// shutdown, before closing the pool, to write what is queued.
type AsyncWriter struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	logger *slog.Logger
	now    func() time.Time

	queue     chan queued
	quit      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	// The deadline of the final drain; set before quit is closed
	closeCtx context.Context

	written atomic.Int64
	dropped atomic.Int64
	failed  atomic.Int64
	// How many of dropped were logged already (the writer's goroutine only)
	reportedDrops int64

	instMu       sync.Mutex
	institutions map[int32]institutionEntry
}

var (
	_ auth.LoginAuditor   = (*AsyncWriter)(nil)
	_ httpx.PolicyAuditor = (*AsyncWriter)(nil)
)

// NewAsyncWriter starts a writer over pool.
func NewAsyncWriter(pool *pgxpool.Pool, logger *slog.Logger) *AsyncWriter {
	if logger == nil {
		logger = slog.Default()
	}
	w := &AsyncWriter{
		pool:         pool,
		q:            db.New(pool),
		logger:       logger,
		now:          time.Now,
		queue:        make(chan queued, writerCapacity),
		quit:         make(chan struct{}),
		done:         make(chan struct{}),
		closeCtx:     context.Background(),
		institutions: make(map[int32]institutionEntry),
	}
	go w.run()
	return w
}

// Record queues ev to be written, reporting whether it was. The actor and
// request details are read from ctx now, on the caller's goroutine, since ctx
// ends with its request. It never blocks.
func (w *AsyncWriter) Record(ctx context.Context, ev Event) bool {
	if ev.InstitutionID <= 0 {
		return false
	}
	ev = enrich(ctx, ev)
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = w.now()
	}
	select {
	case <-w.quit:
		w.dropped.Add(1)
		return false
	default:
	}
	lowPriority := ev.Outcome != OutcomeSuccess && ev.Severity != SeverityCritical
	if lowPriority && len(w.queue) >= lowPriorityLimit {
		w.dropped.Add(1)
		return false
	}
	item := queued{
		ev:       ev,
		changes:  string(BoundedJSON(ev.Changes, MaxPayloadBytes)),
		metadata: string(BoundedJSON(ev.Metadata, MaxPayloadBytes)),
	}
	select {
	case w.queue <- item:
		return true
	default:
		w.dropped.Add(1)
		return false
	}
}

// Stats reports what the writer has done so far.
func (w *AsyncWriter) Stats() WriterStats {
	return WriterStats{Written: w.written.Load(), Dropped: w.dropped.Load(), Failed: w.failed.Load()}
}

// Close stops taking events and writes those queued, giving up when ctx
// ends. Later calls only wait.
func (w *AsyncWriter) Close(ctx context.Context) error {
	w.closeOnce.Do(func() {
		w.closeCtx = ctx
		close(w.quit)
	})
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("audit writer did not drain: %w", ctx.Err())
	}
}

func (w *AsyncWriter) run() {
	defer close(w.done)
	ticker := time.NewTicker(writerInterval)
	defer ticker.Stop()
	lastReport := w.now()

	batch := make([]queued, 0, writerBatchSize)
	flush := func(ctx context.Context) {
		if len(batch) > 0 {
			w.flush(ctx, batch)
			batch = batch[:0]
		}
	}
	for {
		select {
		case item := <-w.queue:
			batch = append(batch, item)
			if len(batch) >= writerBatchSize {
				flush(context.Background())
			}
		case <-ticker.C:
			flush(context.Background())
			if now := w.now(); now.Sub(lastReport) >= dropReportInterval {
				w.reportDrops()
				lastReport = now
			}
		case <-w.quit:
			ctx := w.closeCtx
			for {
				select {
				case item := <-w.queue:
					batch = append(batch, item)
					if len(batch) >= writerBatchSize {
						flush(ctx)
					}
				default:
					flush(ctx)
					w.reportDrops()
					return
				}
			}
		}
	}
}

// reportDrops logs how many events were dropped since it last did. Only the
// writer's goroutine calls it.
func (w *AsyncWriter) reportDrops() {
	total := w.dropped.Load()
	if n := total - w.reportedDrops; n > 0 {
		w.logger.Warn("audit events dropped: the writer's queue was full", "count", n, "total", total)
		w.reportedDrops = total
	}
}

// flush writes the batch, one transaction per institution. When a group's
// insert is refused for one of its rows (an account deleted since, say), its
// rows are written one by one, so the rest are kept.
func (w *AsyncWriter) flush(ctx context.Context, batch []queued) {
	groups := make(map[int32][]queued)
	var order []int32
	for _, item := range batch {
		id := item.ev.InstitutionID
		if _, ok := groups[id]; !ok {
			order = append(order, id)
		}
		groups[id] = append(groups[id], item)
	}
	for _, id := range order {
		items := groups[id]
		err := w.insert(ctx, id, items)
		if err == nil {
			w.written.Add(int64(len(items)))
			continue
		}
		if !rowRefused(err) || len(items) == 1 {
			w.lost(id, len(items), err)
			continue
		}
		for _, item := range items {
			if err := w.insert(ctx, id, []queued{item}); err != nil {
				w.lost(id, 1, err)
				continue
			}
			w.written.Add(1)
		}
	}
}

func (w *AsyncWriter) lost(institutionID int32, n int, err error) {
	w.failed.Add(int64(n))
	w.logger.Warn("failed to write audit events", "count", n, "institution_id", institutionID, "error", err)
}

// rowRefused reports whether err is the database refusing a row's values
// (a data exception or a broken constraint), not failing as a whole.
func rowRefused(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23"))
}

func (w *AsyncWriter) insert(ctx context.Context, institutionID int32, items []queued) error {
	ctx, cancel := context.WithTimeout(ctx, writerTimeout)
	defer cancel()
	n := len(items)
	p := db.InsertAuditLogsBatchParams{
		InstitutionID:   institutionID,
		CreatedAt:       make([]pgtype.Timestamptz, n),
		Category:        make([]string, n),
		Action:          make([]string, n),
		Outcome:         make([]string, n),
		Severity:        make([]string, n),
		ActorUserID:     make([]int64, n),
		ActorRoleID:     make([]int32, n),
		ActorRoleSlug:   make([]string, n),
		ActorIdentifier: make([]string, n),
		ResourceType:    make([]string, n),
		ResourceID:      make([]string, n),
		ResourceLabel:   make([]string, n),
		Summary:         make([]string, n),
		Changes:         make([]string, n),
		Metadata:        make([]string, n),
		RequestID:       make([]string, n),
		IpAddress:       make([]string, n),
		UserAgent:       make([]string, n),
	}
	for i, item := range items {
		ev := item.ev
		p.CreatedAt[i] = pgtype.Timestamptz{Time: ev.CreatedAt, Valid: true}
		p.Category[i] = ev.Category
		p.Action[i] = ev.Action
		p.Outcome[i] = ev.Outcome
		p.Severity[i] = ev.Severity
		if ev.ActorUserID != nil {
			p.ActorUserID[i] = *ev.ActorUserID
		}
		if ev.ActorRoleID != nil {
			p.ActorRoleID[i] = *ev.ActorRoleID
		}
		p.ActorRoleSlug[i] = ev.ActorRoleSlug
		p.ActorIdentifier[i] = ev.ActorIdentifier
		p.ResourceType[i] = ev.ResourceType
		p.ResourceID[i] = ev.ResourceID
		p.ResourceLabel[i] = ev.ResourceLabel
		p.Summary[i] = ev.Summary
		p.Changes[i] = item.changes
		p.Metadata[i] = item.metadata
		p.RequestID[i] = ev.RequestID
		p.IpAddress[i] = ev.IPAddress
		p.UserAgent[i] = ev.UserAgent
	}
	return tenant.WithTenantTx(ctx, w.pool, institutionID, func(tx pgx.Tx) error {
		return w.q.WithTx(tx).InsertAuditLogsBatch(ctx, p)
	})
}

/* ── Sign-ins (auth.LoginAuditor) ────────────────────────── */

// LoginSucceeded records a sign-in.
func (w *AsyncWriter) LoginSucceeded(ctx context.Context, a auth.LoginAttempt) {
	ev := Event{
		InstitutionID:   a.InstitutionID,
		Category:        CategoryAuth,
		Action:          ActionLoginSucceeded,
		Outcome:         OutcomeSuccess,
		Severity:        SeverityInfo,
		ActorRoleSlug:   a.RoleSlug,
		ActorIdentifier: a.Email,
		Summary:         fmt.Sprintf("%s signed in", a.Email),
	}
	if a.UserID > 0 {
		ev.ActorUserID = Ptr(a.UserID)
		ev.ResourceType, ev.ResourceID, ev.ResourceLabel = "user", ID(a.UserID), a.Email
	}
	if a.RoleID > 0 {
		ev.ActorRoleID = Ptr(a.RoleID)
	}
	w.Record(ctx, ev)
}

// LoginFailed records a refused sign-in to an institution that exists. One
// naming an institution that does not is only logged: it has no trail to
// join, and its row could not be written.
func (w *AsyncWriter) LoginFailed(ctx context.Context, a auth.LoginAttempt) {
	if !w.knownInstitution(ctx, a.InstitutionID) {
		w.unknownInstitution(ctx, a.InstitutionID, ActionLoginFailed)
		return
	}
	ev := Event{
		InstitutionID:   a.InstitutionID,
		Category:        CategoryAuth,
		Action:          ActionLoginFailed,
		Outcome:         OutcomeFailure,
		Severity:        SeverityWarning,
		ActorIdentifier: a.Email,
		Summary:         fmt.Sprintf("Failed sign-in as %s", a.Email),
		Metadata:        map[string]any{"reason": a.Reason},
	}
	if a.UserID > 0 {
		ev.ResourceType, ev.ResourceID, ev.ResourceLabel = "user", ID(a.UserID), a.Email
	}
	w.Record(ctx, ev)
}

// LoginThrottled records a sign-in refused for too many failures.
func (w *AsyncWriter) LoginThrottled(ctx context.Context, a auth.LoginAttempt) {
	if !w.knownInstitution(ctx, a.InstitutionID) {
		w.unknownInstitution(ctx, a.InstitutionID, ActionLoginThrottled)
		return
	}
	w.Record(ctx, Event{
		InstitutionID:   a.InstitutionID,
		Category:        CategoryAuth,
		Action:          ActionLoginThrottled,
		Outcome:         OutcomeDenied,
		Severity:        SeverityWarning,
		ActorIdentifier: a.Email,
		Summary:         fmt.Sprintf("Sign-in as %s throttled after repeated failures", a.Email),
		Metadata:        map[string]any{"retry_after_s": int(math.Ceil(a.RetryAfter.Seconds()))},
	})
}

func (w *AsyncWriter) unknownInstitution(ctx context.Context, institutionID int32, action string) {
	// The email is left out: it is a stranger's, unattached to any institution
	w.logger.WarnContext(ctx, "sign-in attempt names an institution that does not exist",
		"action", action, "institution_id", institutionID,
		"ip_address", RequestInfoFrom(ctx).IPAddress, "request_id", RequestInfoFrom(ctx).RequestID)
}

// knownInstitution reports whether the institution exists, from a bounded
// cache. When the lookup itself fails it answers yes: the event is then tried,
// and a batch that cannot be written loses only its own institution's rows.
func (w *AsyncWriter) knownInstitution(ctx context.Context, id int32) bool {
	if id <= 0 {
		return false
	}
	now := w.now()
	w.instMu.Lock()
	entry, ok := w.institutions[id]
	w.instMu.Unlock()
	if ok && now.Before(entry.expires) {
		return entry.exists
	}

	lookupCtx, cancel := context.WithTimeout(ctx, institutionLookupWait)
	defer cancel()
	exists, err := w.q.AuditInstitutionExists(lookupCtx, id)
	if err != nil {
		w.logger.WarnContext(ctx, "failed to look up a sign-in's institution", "institution_id", id, "error", err)
		return true
	}
	w.rememberInstitution(id, exists, now)
	return exists
}

// rememberInstitution caches whether an institution exists, making room
// first when the cache is full.
func (w *AsyncWriter) rememberInstitution(id int32, exists bool, now time.Time) {
	ttl := knownInstitutionTTL
	if !exists {
		ttl = unknownInstitutionTTL
	}
	w.instMu.Lock()
	defer w.instMu.Unlock()
	if len(w.institutions) >= institutionCacheSize {
		w.evictInstitutionsLocked(now)
	}
	w.institutions[id] = institutionEntry{exists: exists, expires: now.Add(ttl)}
}

// evictInstitutionsLocked makes room in a full institution cache (w.instMu
// held), giving up the least valuable entries first, so a flood of sign-ins
// naming made-up institutions can never push real ones out:
//
//  1. every expired entry;
//  2. then, while still full, institutions that do not exist, down to 90%;
//  3. only then, with more real institutions active than the cache holds,
//     the real ones nearest expiry, down to 90%.
func (w *AsyncWriter) evictInstitutionsLocked(now time.Time) {
	for id, e := range w.institutions {
		if !now.Before(e.expires) {
			delete(w.institutions, id)
		}
	}
	if len(w.institutions) < institutionCacheSize {
		return
	}
	target := institutionCacheSize * 9 / 10
	for id, e := range w.institutions {
		if len(w.institutions) < target {
			return
		}
		if !e.exists {
			delete(w.institutions, id)
		}
	}
	if len(w.institutions) < institutionCacheSize {
		return
	}
	type aged struct {
		id      int32
		expires time.Time
	}
	entries := make([]aged, 0, len(w.institutions))
	for id, e := range w.institutions {
		entries = append(entries, aged{id, e.expires})
	}
	slices.SortFunc(entries, func(a, b aged) int { return a.expires.Compare(b.expires) })
	for _, e := range entries[:len(entries)-target] {
		delete(w.institutions, e.id)
	}
}

/* ── Refused requests (httpx.PolicyAuditor) ──────────────── */

// AccessDenied records a request its route's policy refused.
func (w *AsyncWriter) AccessDenied(r *http.Request, policy httpx.Policy) {
	ctx := r.Context()
	institutionID, ok := auth.InstitutionIDFromContext(ctx)
	if !ok {
		return
	}
	w.Record(ctx, Event{
		InstitutionID: institutionID,
		Category:      CategoryAccess,
		Action:        ActionAccessDenied,
		Outcome:       OutcomeDenied,
		Severity:      SeverityWarning,
		ResourceType:  "route",
		ResourceLabel: r.Method + " " + r.URL.Path,
		Summary:       fmt.Sprintf("Refused %s %s: requires %s", r.Method, r.URL.Path, policy.String()),
		Metadata: map[string]any{
			"method":   r.Method,
			"path":     r.URL.Path,
			"required": policy.String(),
		},
	})
}
