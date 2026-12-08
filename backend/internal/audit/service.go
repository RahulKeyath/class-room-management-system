package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
)

// ActionExported is recorded for every export of the trail.
const ActionExported = "audit.exported"

// Service reads an institution's audit trail. Every method is scoped to the
// institution it is given, which handlers take from the authenticated token.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewService creates a new audit service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// Filter narrows the trail to a window (From..To, both inclusive) and,
// optionally, to events matching every field set.
type Filter struct {
	From, To     time.Time
	Category     string
	Action       string
	Outcome      string
	Severity     string
	ActorUserID  int64
	ResourceType string
	ResourceID   string
	RequestID    string
	// Search matches, case-insensitively and literally, part of the summary,
	// action, resource label, actor identifier, request id, or the actor's
	// name or email
	Search string
}

// Cursor is where a page ends: the next starts just below it, in
// (created_at, id) order.
type Cursor struct {
	CreatedAt time.Time
	ID        int64
}

// Item is one event as the console shows it.
type Item struct {
	ID              int64           `json:"id"`
	CreatedAt       string          `json:"created_at"`
	Category        string          `json:"category"`
	Action          string          `json:"action"`
	Outcome         string          `json:"outcome"`
	Severity        string          `json:"severity"`
	ActorUserID     *int64          `json:"actor_user_id"`
	ActorRoleID     *int32          `json:"actor_role_id"`
	ActorRoleSlug   string          `json:"actor_role_slug"`
	ActorIdentifier string          `json:"actor_identifier"`
	ActorName       string          `json:"actor_name"`
	ActorEmail      string          `json:"actor_email"`
	ResourceType    string          `json:"resource_type"`
	ResourceID      string          `json:"resource_id"`
	ResourceLabel   string          `json:"resource_label"`
	Summary         string          `json:"summary"`
	Changes         json.RawMessage `json:"changes"`
	Metadata        json.RawMessage `json:"metadata"`
	RequestID       string          `json:"request_id"`
	IPAddress       string          `json:"ip_address"`
	UserAgent       string          `json:"user_agent"`

	cursor Cursor
}

// Window is the span a page or export covers, as RFC 3339 times.
type Window struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Page is a page of events, newest first.
type Page struct {
	Items []Item `json:"items"`
	// NextCursor fetches the page after this one; empty on the last
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Window     Window `json:"window"`
}

// Stats are the console's headline figures.
type Stats struct {
	// Days is the window the totals cover
	Days              int   `json:"days"`
	TotalEvents       int64 `json:"total_events"`
	Last24h           int64 `json:"last_24h"`
	FailedLogins24h   int64 `json:"failed_logins_24h"`
	DeniedRequests24h int64 `json:"denied_requests_24h"`
	// Role and department changes over the window
	AccessChanges int64 `json:"access_changes_7d"`
	// Critical events over the window
	CriticalEvents int64 `json:"critical_events_7d"`
}

func timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func optionalText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}

// params are the list query's parameters; the search query takes the same,
// and the pattern.
func (f Filter) params(institutionID int32, after *Cursor, limit int) db.ListAuditLogsCursorParams {
	p := db.ListAuditLogsCursorParams{
		InstitutionID: institutionID,
		FromAt:        timestamptz(f.From),
		ToAt:          timestamptz(f.To),
		Category:      optionalText(f.Category),
		Action:        optionalText(f.Action),
		Outcome:       optionalText(f.Outcome),
		Severity:      optionalText(f.Severity),
		ResourceType:  optionalText(f.ResourceType),
		ResourceID:    optionalText(f.ResourceID),
		RequestID:     optionalText(f.RequestID),
		PageLimit:     int32(limit),
	}
	if f.ActorUserID > 0 {
		p.ActorUserID = pgtype.Int8{Int64: f.ActorUserID, Valid: true}
	}
	if after != nil {
		p.BeforeCreatedAt = timestamptz(after.CreatedAt)
		p.BeforeID = after.ID
	}
	return p
}

// queryEvents reads up to limit of the institution's events matching f,
// newest first and below after when it is given, reporting whether more
// match. Without a search it runs the plain listing, so the listing's plan
// never carries a search predicate it does not use. A search must run in a
// transaction (q bound to it), where it is planned for its own pattern.
func queryEvents(ctx context.Context, q *db.Queries, institutionID int32, f Filter, after *Cursor, limit int) ([]Item, bool, error) {
	// One more than asked for tells whether there are more, without counting
	p := f.params(institutionID, after, limit+1)
	var rows []db.ListAuditLogsCursorRow
	if f.Search == "" {
		var err error
		if rows, err = q.ListAuditLogsCursor(ctx, p); err != nil {
			return nil, false, fmt.Errorf("failed to list audit events: %w", err)
		}
	} else {
		if err := q.UseCustomPlans(ctx); err != nil {
			return nil, false, fmt.Errorf("failed to prepare the audit search: %w", err)
		}
		found, err := q.SearchAuditLogsCursor(ctx, db.SearchAuditLogsCursorParams{
			InstitutionID:   p.InstitutionID,
			FromAt:          p.FromAt,
			ToAt:            p.ToAt,
			BeforeCreatedAt: p.BeforeCreatedAt,
			BeforeID:        p.BeforeID,
			Category:        p.Category,
			Action:          p.Action,
			Outcome:         p.Outcome,
			Severity:        p.Severity,
			ActorUserID:     p.ActorUserID,
			ResourceType:    p.ResourceType,
			ResourceID:      p.ResourceID,
			RequestID:       p.RequestID,
			Search:          "%" + httpx.LikeEscaper.Replace(f.Search) + "%",
			PageLimit:       p.PageLimit,
		})
		if err != nil {
			return nil, false, fmt.Errorf("failed to search audit events: %w", err)
		}
		rows = make([]db.ListAuditLogsCursorRow, len(found))
		for i, r := range found {
			// The two queries return the same columns
			rows[i] = db.ListAuditLogsCursorRow(r)
		}
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	items := make([]Item, len(rows))
	for i, r := range rows {
		items[i] = buildItem(r)
	}
	return items, more, nil
}

func buildItem(r db.ListAuditLogsCursorRow) Item {
	item := Item{
		ID:              r.ID,
		CreatedAt:       r.CreatedAt.Time.UTC().Format(time.RFC3339Nano),
		Category:        r.Category,
		Action:          r.Action,
		Outcome:         r.Outcome,
		Severity:        r.Severity,
		ActorRoleSlug:   r.ActorRoleSlug,
		ActorIdentifier: r.ActorIdentifier,
		ActorName:       r.ActorName,
		ActorEmail:      r.ActorEmail,
		ResourceType:    r.ResourceType,
		ResourceID:      r.ResourceID,
		ResourceLabel:   r.ResourceLabel,
		Summary:         r.Summary,
		Changes:         json.RawMessage(r.Changes),
		Metadata:        json.RawMessage(r.Metadata),
		RequestID:       r.RequestID,
		IPAddress:       r.IpAddress,
		UserAgent:       r.UserAgent,
		cursor:          Cursor{CreatedAt: r.CreatedAt.Time, ID: r.ID},
	}
	if r.ActorUserID.Valid {
		item.ActorUserID = &r.ActorUserID.Int64
	}
	if r.ActorRoleID.Valid {
		item.ActorRoleID = &r.ActorRoleID.Int32
	}
	if len(item.Changes) == 0 {
		item.Changes = json.RawMessage("{}")
	}
	if len(item.Metadata) == 0 {
		item.Metadata = json.RawMessage("{}")
	}
	return item
}

// List returns up to limit of the institution's events matching f, newest
// first, starting below after when it is given.
func (s *Service) List(ctx context.Context, institutionID int32, f Filter, after *Cursor, limit int) (*Page, error) {
	var items []Item
	var more bool
	read := func(q *db.Queries) (err error) {
		items, more, err = queryEvents(ctx, q, institutionID, f, after, limit)
		return err
	}
	var err error
	if f.Search == "" {
		err = read(s.q)
	} else {
		err = s.readTx(ctx, read)
	}
	if err != nil {
		return nil, err
	}
	page := &Page{
		Items:   items,
		HasMore: more,
		Window:  Window{From: f.From.UTC().Format(time.RFC3339Nano), To: f.To.UTC().Format(time.RFC3339Nano)},
	}
	if more && len(items) > 0 {
		page.NextCursor = EncodeCursor(page.Items[len(page.Items)-1].cursor)
	}
	return page, nil
}

// readTx runs fn in a read-only transaction.
func (s *Service) readTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Stats returns the institution's figures over the last days days, and the
// last day's, as of now.
func (s *Service) Stats(ctx context.Context, institutionID int32, days int, now time.Time) (*Stats, error) {
	row, err := s.q.GetAuditStats(ctx, db.GetAuditStatsParams{
		InstitutionID: institutionID,
		FromAt:        timestamptz(now.AddDate(0, 0, -days)),
		ToAt:          timestamptz(now),
		Since:         timestamptz(now.Add(-24 * time.Hour)),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to compute audit stats: %w", err)
	}
	return &Stats{
		Days:              days,
		TotalEvents:       row.TotalEvents,
		Last24h:           row.Last24h,
		FailedLogins24h:   row.FailedLogins24h,
		DeniedRequests24h: row.DeniedRequests24h,
		AccessChanges:     row.AccessChanges,
		CriticalEvents:    row.CriticalEvents,
	}, nil
}

// Export returns up to maxRows of the institution's events matching f,
// newest first, reporting whether more matched, and records the export in
// the same transaction: when it cannot be recorded, nothing is exported.
func (s *Service) Export(ctx context.Context, institutionID int32, f Filter, maxRows int) ([]Item, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	items, truncated, err := queryEvents(ctx, q, institutionID, f, nil, maxRows)
	if err != nil {
		return nil, false, err
	}

	summary := fmt.Sprintf("Exported %d audit events", len(items))
	if truncated {
		summary += fmt.Sprintf(" (capped at %d)", maxRows)
	}
	if err := LogTx(ctx, q, Event{
		InstitutionID: institutionID,
		Category:      CategorySystem,
		Action:        ActionExported,
		Outcome:       OutcomeSuccess,
		Severity:      SeverityWarning,
		ResourceType:  "audit_log",
		ResourceLabel: "CSV export",
		Summary:       summary,
		Metadata: map[string]any{
			"filters":        f.describe(),
			"exported_count": len(items),
			"truncated":      truncated,
			"format":         "csv",
		},
	}); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, fmt.Errorf("failed to commit audit export: %w", err)
	}
	return items, truncated, nil
}

// describe is the filter as the export's event keeps it: what was set.
func (f Filter) describe() map[string]any {
	out := map[string]any{
		"from": f.From.UTC().Format(time.RFC3339),
		"to":   f.To.UTC().Format(time.RFC3339),
	}
	for k, v := range map[string]string{
		"category": f.Category, "action": f.Action, "outcome": f.Outcome, "severity": f.Severity,
		"resource_type": f.ResourceType, "resource_id": f.ResourceID, "request_id": f.RequestID, "q": f.Search,
	} {
		if v != "" {
			out[k] = v
		}
	}
	if f.ActorUserID > 0 {
		out["actor_user_id"] = f.ActorUserID
	}
	return out
}
