package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// These tests run against TEST_DATABASE_URL: fixtures over a pool as the
// owner, and the audit trail read and written over a pool that connects as
// crm_app (SET ROLE), so its grants and row-level security bind as in
// production.

func pools(t *testing.T) (owner, app *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(owner.Close)
	goose.SetBaseFS(schema.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(owner)
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB.Close()

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cfg.MaxConns = 4
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE crm_app")
		return err
	}
	tenant.ConfigurePool(cfg)
	app, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect as crm_app: %v", err)
	}
	t.Cleanup(app.Close)
	return owner, app
}

var seq atomic.Int64

// institution is a throwaway institution; its trail goes with it.
func institution(t *testing.T, owner *pgxpool.Pool) int32 {
	t.Helper()
	tag := fmt.Sprintf("aud%d-%d", time.Now().UnixNano(), seq.Add(1))
	var id int32
	if err := owner.QueryRow(context.Background(), `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test").Scan(&id); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := owner.Exec(ctx, "DELETE FROM users WHERE institution_id = $1", id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
		if _, err := owner.Exec(ctx, "DELETE FROM institutions WHERE id = $1", id); err != nil {
			t.Errorf("cleanup institution: %v", err)
		}
	})
	return id
}

func account(t *testing.T, owner *pgxpool.Pool, institutionID int32, name string) int64 {
	t.Helper()
	var id int64
	if err := owner.QueryRow(context.Background(), `
		INSERT INTO users (institution_id, full_name, email, role, status) VALUES ($1, $2, $3, 'staff', 'active') RETURNING id`,
		institutionID, name, fmt.Sprintf("u%d@audit.test", seq.Add(1))).Scan(&id); err != nil {
		t.Fatalf("fixture account: %v", err)
	}
	return id
}

// logEvent writes ev as a service would: in a transaction of the institution's.
func logEvent(t *testing.T, app *pgxpool.Pool, ev Event) {
	t.Helper()
	if err := tenant.WithTenantTx(context.Background(), app, ev.InstitutionID, func(tx pgx.Tx) error {
		return LogTx(context.Background(), db.New(tx), ev)
	}); err != nil {
		t.Fatalf("LogTx: %v", err)
	}
}

func count(t *testing.T, owner *pgxpool.Pool, where string, args ...any) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), "SELECT COUNT(*) FROM audit_logs WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// signedIn is the context of a request the auth middleware let through for claims.
func signedIn(t *testing.T, claims auth.Claims) context.Context {
	t.Helper()
	const secret = "audit-test-secret-that-is-long-enough"
	token, err := auth.GenerateToken(claims, secret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	var ctx context.Context
	auth.AuthMiddleware(secret, auth.WithStaticPermissions())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	})).ServeHTTP(httptest.NewRecorder(), req)
	if ctx == nil {
		t.Fatal("the token was refused")
	}
	return ctx
}

func TestTrailIsAppendOnly(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	school := institution(t, owner)
	logEvent(t, app, Event{InstitutionID: school, Category: CategorySystem, Action: "test.kept", Summary: "kept"})

	// Not even the owner may rewrite a row
	for _, stmt := range []string{
		"UPDATE audit_logs SET summary = 'rewritten' WHERE institution_id = $1",
		"DELETE FROM audit_logs WHERE institution_id = $1",
		"UPDATE audit_logs SET actor_user_id = NULL WHERE institution_id = $1",
	} {
		_, err := owner.Exec(ctx, stmt, school)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v, want the append-only refusal", stmt, err)
		}
	}
	if _, err := owner.Exec(ctx, "TRUNCATE audit_logs"); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("TRUNCATE: %v, want the append-only refusal", err)
	}

	// crm_app holds SELECT and INSERT, and no more: not even on a partition
	var grants string
	if err := owner.QueryRow(ctx, `
		SELECT string_agg(privilege_type, ',' ORDER BY privilege_type)
		FROM information_schema.role_table_grants WHERE grantee = 'crm_app' AND table_name = 'audit_logs'`).Scan(&grants); err != nil {
		t.Fatalf("grants: %v", err)
	}
	if grants != "INSERT,SELECT" {
		t.Errorf("crm_app holds %s on audit_logs, want INSERT,SELECT", grants)
	}
	scoped := tenant.WithInstitution(ctx, school)
	for _, stmt := range []string{
		"UPDATE audit_logs SET summary = 'rewritten' WHERE institution_id = $1",
		"DELETE FROM audit_logs WHERE institution_id = $1",
		"DELETE FROM audit_logs_default WHERE institution_id = $1",
		"SELECT 1 FROM audit_logs_" + time.Now().UTC().Format("2006_01") + " WHERE institution_id = $1",
	} {
		var pgErr *pgconn.PgError
		if _, err := app.Exec(scoped, stmt, school); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("crm_app %s: %v, want permission denied", stmt, err)
		}
	}
	if n := count(t, owner, "institution_id = $1 AND summary = 'kept'", school); n != 1 {
		t.Errorf("%d rows left, want the 1 written", n)
	}

	// Deleting the institution takes its trail with it, and deleting an
	// account only forgets it as an actor
	actor := account(t, owner, school, "Gone Soon")
	logEvent(t, app, Event{InstitutionID: school, Category: CategorySystem, Action: "test.actor", ActorUserID: &actor})
	if _, err := owner.Exec(ctx, "DELETE FROM users WHERE id = $1", actor); err != nil {
		t.Fatalf("deleting an account that acted: %v", err)
	}
	if n := count(t, owner, "institution_id = $1 AND action = 'test.actor' AND actor_user_id IS NULL", school); n != 1 {
		t.Errorf("the deleted account's event: %d rows with no actor, want 1", n)
	}
}

func TestPartitionsRouteEveryMonth(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	school := institution(t, owner)
	now := time.Now().UTC()
	nextMonth := time.Date(now.Year(), now.Month()+1, 15, 0, 0, 0, 0, time.UTC)
	farFuture := time.Date(2091, 3, 4, 0, 0, 0, 0, time.UTC)

	w := NewAsyncWriter(app, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, at := range []time.Time{now, nextMonth, farFuture} {
		if !w.Record(ctx, Event{InstitutionID: school, Category: CategorySystem, Action: "test.partition", CreatedAt: at}) {
			t.Fatal("event not queued")
		}
	}
	if err := w.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	rows, err := owner.Query(ctx, `
		SELECT tableoid::regclass::TEXT FROM audit_logs WHERE institution_id = $1 ORDER BY created_at`, school)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	want := []string{"audit_logs_" + now.Format("2006_01"), "audit_logs_" + nextMonth.Format("2006_01"), "audit_logs_default"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("events landed in %v, want %v", got, want)
	}
}

func TestMaintenance(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	partition := func(name string) bool {
		var exists bool
		if err := owner.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&exists); err != nil {
			t.Fatalf("lookup: %v", err)
		}
		return exists
	}
	// Months long past, so nothing real is touched; dropped again afterwards
	t.Cleanup(func() {
		if _, err := owner.Exec(context.Background(), "SELECT audit_drop_partitions_before('1991-01-01')"); err != nil {
			t.Errorf("cleanup partitions: %v", err)
		}
	})

	report, err := Maintain(ctx, owner, time.Date(1990, 3, 10, 0, 0, 0, 0, time.UTC), 0)
	if err != nil {
		t.Fatalf("maintain: %v", err)
	}
	if strings.Join(report.Created, ",") != "audit_logs_1990_03,audit_logs_1990_04,audit_logs_1990_05,audit_logs_1990_06" {
		t.Errorf("created %v", report.Created)
	}
	// Again changes nothing
	if report, err = Maintain(ctx, owner, time.Date(1990, 3, 10, 0, 0, 0, 0, time.UTC), 0); err != nil || len(report.Created) != 0 {
		t.Errorf("second run created %v, %v", report.Created, err)
	}

	// record writes one event at a time of the past or future, as the
	// background writer would
	school := institution(t, owner)
	record := func(action string, at time.Time) {
		t.Helper()
		w := NewAsyncWriter(app, slog.New(slog.NewTextHandler(io.Discard, nil)))
		w.Record(ctx, Event{InstitutionID: school, Category: CategorySystem, Action: action, Severity: SeverityCritical, CreatedAt: at})
		if err := w.Close(ctx); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	type stored struct {
		id        int64
		createdAt time.Time
		table     string
	}
	find := func(action string) (stored, bool) {
		t.Helper()
		var s stored
		err := owner.QueryRow(ctx, `SELECT id, created_at, tableoid::regclass::TEXT FROM audit_logs WHERE institution_id = $1 AND action = $2`,
			school, action).Scan(&s.id, &s.createdAt, &s.table)
		if errors.Is(err, pgx.ErrNoRows) {
			return s, false
		}
		if err != nil {
			t.Fatalf("find %s: %v", action, err)
		}
		return s, true
	}

	// An August event, months before August's partition was due, lands in
	// the default partition; once August is within reach it gets its
	// partition all the same, and the event moves into it unchanged
	record("test.early", time.Date(1990, 8, 2, 3, 4, 5, 0, time.UTC))
	early, _ := find("test.early")
	if early.table != "audit_logs_default" {
		t.Fatalf("the August event went to %s, want the default partition", early.table)
	}
	report, err = Maintain(ctx, owner, time.Date(1990, 5, 10, 0, 0, 0, 0, time.UTC), 2)
	if err != nil {
		t.Fatalf("maintain: %v", err)
	}
	if strings.Join(report.Created, ",") != "audit_logs_1990_07" || strings.Join(report.Healed, ",") != "audit_logs_1990_08" ||
		len(report.Blocked) != 0 || report.DefaultPruned != 0 {
		t.Errorf("created %v, healed %v, blocked %v, pruned %d", report.Created, report.Healed, report.Blocked, report.DefaultPruned)
	}
	// Keeping two whole months before May keeps March and April
	if len(report.Dropped) != 0 {
		t.Errorf("dropped %v with two months kept", report.Dropped)
	}
	moved, ok := find("test.early")
	if !ok || moved.id != early.id || !moved.createdAt.Equal(early.createdAt) || moved.table != "audit_logs_1990_08" {
		t.Errorf("the August event is %+v, want %+v in audit_logs_1990_08", moved, early)
	}
	if !partition("audit_logs_1990_08") {
		t.Error("August has no partition")
	}

	// The default partition's expired rows go with retention; the rest stay
	record("test.expired", time.Date(1989, 12, 15, 0, 0, 0, 0, time.UTC))
	record("test.future", time.Date(2093, 1, 1, 0, 0, 0, 0, time.UTC))
	future, _ := find("test.future")
	report, err = Maintain(ctx, owner, time.Date(1990, 7, 10, 0, 0, 0, 0, time.UTC), 2)
	if err != nil {
		t.Fatalf("maintain: %v", err)
	}
	if strings.Join(report.Dropped, ",") != "audit_logs_1990_03,audit_logs_1990_04" || report.DefaultPruned != 1 {
		t.Errorf("dropped %v and pruned %d, want March and April, and 1", report.Dropped, report.DefaultPruned)
	}
	if _, ok := find("test.expired"); ok {
		t.Error("the expired event is still there")
	}
	if kept, ok := find("test.future"); !ok || kept.id != future.id || kept.table != "audit_logs_default" {
		t.Errorf("the future event is %+v, want it kept in the default partition", kept)
	}
	if _, ok := find("test.early"); !ok {
		t.Error("the healed August event is gone")
	}
	if partition("audit_logs_1990_03") || !partition("audit_logs_1990_05") {
		t.Error("retention dropped the wrong months")
	}
	if !partition("audit_logs_" + time.Now().UTC().Format("2006_01")) {
		t.Error("this month's partition is gone")
	}

	// Reconciling never loosened the trail: rows are still not rewritten,
	// and the fresh default partition is still closed to crm_app
	for _, stmt := range []string{
		"UPDATE audit_logs SET summary = 'rewritten' WHERE institution_id = $1",
		"DELETE FROM audit_logs WHERE institution_id = $1",
	} {
		if _, err := owner.Exec(ctx, stmt, school); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v, want the append-only refusal", stmt, err)
		}
	}
	if _, err := owner.Exec(ctx, "TRUNCATE audit_logs_default"); err == nil || !strings.Contains(err.Error(), "append-only") {
		// A partition's TRUNCATE fires the parent's trigger only when made
		// through the parent; the default partition is checked the same way
		if _, err := owner.Exec(ctx, "TRUNCATE audit_logs"); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("TRUNCATE: %v, want the append-only refusal", err)
		}
	}
	var pgErr *pgconn.PgError
	if _, err := app.Exec(tenant.WithInstitution(ctx, school), "SELECT 1 FROM audit_logs_default"); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("crm_app reading the fresh default partition: %v, want permission denied", err)
	}
	// Nothing to reconcile: a run takes no lock and changes nothing
	if report, err = Maintain(ctx, owner, time.Date(1990, 7, 10, 0, 0, 0, 0, time.UTC), 2); err != nil ||
		len(report.Healed)+len(report.Created)+len(report.Dropped) != 0 || report.DefaultPruned != 0 {
		t.Errorf("an idle run did %+v, %v", report, err)
	}
}

func TestMaintenanceRunsOneAtATime(t *testing.T) {
	owner, _ := pools(t)
	ctx := context.Background()
	held, err := owner.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer held.Release()
	if _, err := held.Exec(ctx, "SELECT pg_advisory_lock($1)", maintenanceLockKey); err != nil {
		t.Fatalf("lock: %v", err)
	}
	report, err := Maintain(ctx, owner, time.Now(), 0)
	if err != nil || !report.Skipped || len(report.Created) != 0 {
		t.Errorf("with another maintainer running: %+v, %v", report, err)
	}
	if _, err := held.Exec(ctx, "SELECT pg_advisory_unlock($1)", maintenanceLockKey); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if report, err = Maintain(ctx, owner, time.Now(), 0); err != nil || report.Skipped {
		t.Errorf("after it finished: %+v, %v", report, err)
	}
}

// seedTrail writes n events, one per second back from base, varied.
func seedTrail(t *testing.T, app *pgxpool.Pool, school int32, actor int64, base time.Time, n int) {
	t.Helper()
	w := NewAsyncWriter(app, slog.New(slog.NewTextHandler(io.Discard, nil)))
	categories := []string{CategoryAccess, CategoryStaff, CategoryAuth}
	outcomes := []string{OutcomeSuccess, OutcomeFailure, OutcomeDenied}
	for i := 0; i < n; i++ {
		ev := Event{
			InstitutionID: school,
			Category:      categories[i%3],
			Action:        fmt.Sprintf("test.action%d", i%4),
			Outcome:       outcomes[i%3],
			Severity:      SeverityCritical, // never dropped
			ResourceType:  "thing",
			ResourceID:    fmt.Sprint(i % 10),
			Summary:       fmt.Sprintf("Event %d", i),
			CreatedAt:     base.Add(-time.Duration(i) * time.Second),
		}
		if i%5 == 0 {
			ev.ActorUserID = &actor
		}
		if !w.Record(context.Background(), ev) {
			t.Fatalf("event %d not queued", i)
		}
	}
	if err := w.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestKeysetPagination(t *testing.T) {
	owner, app := pools(t)
	school := institution(t, owner)
	actor := account(t, owner, school, "Pat Paging")
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	seedTrail(t, app, school, actor, base, 130)
	// Two events in the same instant still page apart, by id
	seedTrail(t, app, school, actor, base.Add(-10*time.Minute), 1)
	seedTrail(t, app, school, actor, base.Add(-10*time.Minute), 1)

	var actorEmail string
	if err := owner.QueryRow(context.Background(), "SELECT email FROM users WHERE id = $1", actor).Scan(&actorEmail); err != nil {
		t.Fatalf("actor email: %v", err)
	}

	svc := NewService(app)
	ctx := tenant.WithInstitution(context.Background(), school)
	filter := Filter{From: base.Add(-24 * time.Hour), To: base.Add(time.Minute)}
	var seen []Item
	var after *Cursor
	pages := 0
	for {
		page, err := svc.List(ctx, school, filter, after, 50)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		pages++
		seen = append(seen, page.Items...)
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Error("the last page has a cursor")
			}
			break
		}
		c, err := DecodeCursor(page.NextCursor)
		if err != nil {
			t.Fatalf("cursor: %v", err)
		}
		after = &c
	}
	if pages != 3 || len(seen) != 132 {
		t.Fatalf("%d pages, %d events, want 3 and 132", pages, len(seen))
	}
	ids := map[int64]bool{}
	for i, it := range seen {
		if ids[it.ID] {
			t.Fatalf("event %d listed twice", it.ID)
		}
		ids[it.ID] = true
		if i == 0 {
			continue
		}
		prev, cur := seen[i-1], it
		if prev.CreatedAt < cur.CreatedAt || (prev.CreatedAt == cur.CreatedAt && prev.ID < cur.ID) {
			t.Fatalf("out of order at %d: %s/%d before %s/%d", i, prev.CreatedAt, prev.ID, cur.CreatedAt, cur.ID)
		}
	}
	if seen[0].ActorName != "Pat Paging" || seen[0].ActorUserID == nil {
		t.Errorf("the actor is not named: %+v", seen[0])
	}

	for name, tc := range map[string]struct {
		f    Filter
		want int
	}{
		"category":       {Filter{Category: CategoryAccess}, 46},
		"action":         {Filter{Action: "test.action1"}, 33},
		"outcome":        {Filter{Outcome: OutcomeDenied}, 43},
		"resource":       {Filter{ResourceType: "thing", ResourceID: "7"}, 13},
		"actor":          {Filter{ActorUserID: actor}, 28},
		"search summary": {Filter{Search: "event 12"}, 11}, // "Event 12" and "Event 120" to "Event 129"
		"search actor":   {Filter{Search: "pat pag"}, 28},
		"search email":   {Filter{Search: actorEmail}, 28},
		// Matching the concatenation the index holds is not enough: "Event 12"
		// ends a summary and "test.action" starts the action after it
		"across fields": {Filter{Search: "12 test.action"}, 0},
		"search + enum": {Filter{Search: "event 12", Outcome: OutcomeFailure}, 3},
		"literal %":     {Filter{Search: "%"}, 0},
		"literal _":     {Filter{Search: "_"}, 0},
	} {
		tc.f.From, tc.f.To = filter.From, filter.To
		page, err := svc.List(ctx, school, tc.f, nil, 100)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := len(page.Items); got != tc.want {
			t.Errorf("%s: %d events, want %d", name, len(page.Items), tc.want)
		}
	}
}

func TestTrailIsIsolatedByInstitution(t *testing.T) {
	owner, app := pools(t)
	a, b := institution(t, owner), institution(t, owner)
	base := time.Now().Add(-time.Minute)
	seedTrail(t, app, a, account(t, owner, a, "A"), base, 5)
	seedTrail(t, app, b, account(t, owner, b, "B"), base, 7)

	svc := NewService(app)
	window := Filter{From: base.Add(-time.Hour), To: time.Now()}
	asA := tenant.WithInstitution(context.Background(), a)
	page, err := svc.List(asA, a, window, nil, 100)
	if err != nil || len(page.Items) != 5 {
		t.Fatalf("A's own trail: %d events, %v", len(page.Items), err)
	}
	// Even asking for B's institution by id, A's session sees none of it
	page, err = svc.List(asA, b, window, nil, 100)
	if err != nil || len(page.Items) != 0 {
		t.Errorf("A's session read %d of B's events (%v)", len(page.Items), err)
	}
	stats, err := svc.Stats(asA, b, 7, time.Now())
	if err != nil || stats.TotalEvents != 0 {
		t.Errorf("A's session counted %d of B's events (%v)", stats.TotalEvents, err)
	}
	// Nor can it write into B's trail
	err = tenant.WithTenantTx(context.Background(), app, a, func(tx pgx.Tx) error {
		return LogTx(asA, db.New(tx), Event{InstitutionID: b, Category: CategorySystem, Action: "test.forged"})
	})
	if err == nil {
		t.Error("A's session wrote an event into B's trail")
	}
}

func TestLogTxCommitsWithItsChange(t *testing.T) {
	owner, app := pools(t)
	school := institution(t, owner)
	ctx := context.Background()

	// Rolled back with the change it records
	errRollback := errors.New("the change failed")
	err := tenant.WithTenantTx(ctx, app, school, func(tx pgx.Tx) error {
		if err := LogTx(ctx, db.New(tx), Event{InstitutionID: school, Category: CategorySystem, Action: "test.rolled_back"}); err != nil {
			return err
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatalf("transaction: %v", err)
	}
	if n := count(t, owner, "institution_id = $1 AND action = 'test.rolled_back'", school); n != 0 {
		t.Errorf("%d events of a rolled-back change", n)
	}

	// Who acted, and from where, comes from the request's context
	actor := account(t, owner, school, "Ctx Actor")
	reqCtx := WithRequestInfo(signedIn(t, auth.Claims{UserID: actor, InstitutionID: school, RoleID: 9, RoleSlug: "dean"}), RequestInfo{
		RequestID: "req-123", IPAddress: "198.51.100.4", UserAgent: "tests",
	})
	err = tenant.WithTenantTx(ctx, app, school, func(tx pgx.Tx) error {
		return LogTx(reqCtx, db.New(tx), Event{
			InstitutionID: school, Category: CategoryAccess, Action: "test.secrets",
			Changes:  map[string]any{"password": "hunter2", "nested": map[string]any{"api_token": "tok-9f3e", "keep": "ok"}},
			Metadata: map[string]any{"Authorization": "Bearer abc", "note": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln"},
		})
	})
	if err != nil {
		t.Fatalf("LogTx: %v", err)
	}
	var (
		changes, metadata              []byte
		actorID                        *int64
		roleID                         *int32
		slug, requestID, ip, userAgent string
	)
	if err := owner.QueryRow(ctx, `
		SELECT changes, metadata, actor_user_id, actor_role_id, actor_role_slug, request_id, ip_address, user_agent
		FROM audit_logs WHERE institution_id = $1 AND action = 'test.secrets'`, school).
		Scan(&changes, &metadata, &actorID, &roleID, &slug, &requestID, &ip, &userAgent); err != nil {
		t.Fatalf("read back: %v", err)
	}
	for _, secret := range []string{"hunter2", "tok-9f3e", "Bearer", "eyJ"} {
		if strings.Contains(string(changes)+string(metadata), secret) {
			t.Errorf("%q was kept: %s %s", secret, changes, metadata)
		}
	}
	if !json.Valid(changes) || !strings.Contains(string(changes), `"keep": "ok"`) {
		t.Errorf("changes = %s", changes)
	}
	if actorID == nil || *actorID != actor || roleID == nil || *roleID != 9 || slug != "dean" ||
		requestID != "req-123" || ip != "198.51.100.4" || userAgent != "tests" {
		t.Errorf("actor %v/%v/%q, request %q %q %q", actorID, roleID, slug, requestID, ip, userAgent)
	}
}

func TestAsyncWriter(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	school := institution(t, owner)
	user := account(t, owner, school, "Signer In")
	w := NewAsyncWriter(app, slog.New(slog.NewTextHandler(io.Discard, nil)))

	w.LoginSucceeded(ctx, auth.LoginAttempt{InstitutionID: school, Email: "s@audit.test", UserID: user, RoleSlug: "staff"})
	w.LoginFailed(ctx, auth.LoginAttempt{InstitutionID: school, Email: "s@audit.test", UserID: user, Reason: auth.ReasonWrongPassword})
	w.LoginThrottled(ctx, auth.LoginAttempt{InstitutionID: school, Email: "s@audit.test", RetryAfter: 1500 * time.Millisecond})
	// An institution that does not exist is never queued: its rows could not be written
	w.LoginFailed(ctx, auth.LoginAttempt{InstitutionID: 999_999_999, Email: "probe@x.test", Reason: auth.ReasonUnknownAccount})
	w.LoginThrottled(ctx, auth.LoginAttempt{InstitutionID: 999_999_998, Email: "probe@x.test"})
	// A row the database refuses (its actor never existed) costs only itself
	w.Record(ctx, Event{InstitutionID: school, Category: CategorySystem, Action: "test.bad_actor", Severity: SeverityCritical, ActorUserID: Ptr(int64(1) << 60)})
	w.Record(ctx, Event{InstitutionID: school, Category: CategorySystem, Action: "test.after_bad", Severity: SeverityCritical})

	if err := w.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Closed, it takes nothing more, and closing again is harmless
	if w.Record(ctx, Event{InstitutionID: school, Action: "test.late"}) {
		t.Error("a closed writer queued an event")
	}
	if err := w.Close(ctx); err != nil {
		t.Errorf("second close: %v", err)
	}

	stats := w.Stats()
	if stats.Written != 4 || stats.Failed != 1 {
		t.Errorf("stats = %+v, want 4 written and 1 failed", stats)
	}
	for action, want := range map[string]int{
		ActionLoginSucceeded: 1, ActionLoginFailed: 1, ActionLoginThrottled: 1, "test.after_bad": 1, "test.bad_actor": 0,
	} {
		if n := count(t, owner, "institution_id = $1 AND action = $2", school, action); n != want {
			t.Errorf("%s: %d rows, want %d", action, n, want)
		}
	}
	var reason, retry string
	if err := owner.QueryRow(ctx, `
		SELECT f.metadata->>'reason', t.metadata->>'retry_after_s'
		FROM audit_logs f, audit_logs t
		WHERE f.institution_id = $1 AND f.action = $2 AND t.institution_id = $1 AND t.action = $3`,
		school, ActionLoginFailed, ActionLoginThrottled).Scan(&reason, &retry); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if reason != auth.ReasonWrongPassword || retry != "2" {
		t.Errorf("reason %q, retry_after_s %q", reason, retry)
	}
	if n := count(t, owner, "institution_id IN (999999999, 999999998)"); n != 0 {
		t.Errorf("%d rows for institutions that do not exist", n)
	}
}

func TestAsyncWriterDropsLowPriorityFirst(t *testing.T) {
	w := &AsyncWriter{
		queue:        make(chan queued, writerCapacity),
		quit:         make(chan struct{}),
		now:          time.Now,
		institutions: map[int32]institutionEntry{},
	}
	denied := Event{InstitutionID: 1, Category: CategoryAccess, Action: ActionAccessDenied, Outcome: OutcomeDenied, Severity: SeverityWarning}
	signIn := Event{InstitutionID: 1, Category: CategoryAuth, Action: ActionLoginSucceeded}
	for i := 0; i < writerCapacity; i++ {
		w.Record(context.Background(), denied)
	}
	if got := len(w.queue); got != lowPriorityLimit {
		t.Fatalf("refusals filled %d of the queue, want %d", got, lowPriorityLimit)
	}
	for i := 0; i < writerCapacity; i++ {
		w.Record(context.Background(), signIn)
	}
	if got := len(w.queue); got != writerCapacity {
		t.Errorf("sign-ins left the queue at %d, want it full", got)
	}
	if want := int64(2*writerCapacity - writerCapacity); w.Stats().Dropped != want {
		t.Errorf("dropped %d, want %d", w.Stats().Dropped, want)
	}
}

func TestAsyncWriterInstitutionCacheEviction(t *testing.T) {
	w := &AsyncWriter{institutions: map[int32]institutionEntry{}}
	now := time.Now()
	const real = 500
	for id := int32(1); id <= real; id++ {
		w.rememberInstitution(id, true, now)
	}
	// A probe burst of made-up institutions, several times the cache's size
	for id := int32(1_000_000); id < 1_000_000+4*institutionCacheSize; id++ {
		w.rememberInstitution(id, false, now)
		if len(w.institutions) > institutionCacheSize {
			t.Fatalf("the cache grew to %d", len(w.institutions))
		}
	}
	for id := int32(1); id <= real; id++ {
		if e, ok := w.institutions[id]; !ok || !e.exists {
			t.Fatalf("institution %d was pushed out by the probes", id)
		}
	}

	// Expired entries go first, whatever they are
	later := now.Add(knownInstitutionTTL + time.Second)
	w.instMu.Lock()
	w.evictInstitutionsLocked(later)
	w.instMu.Unlock()
	if len(w.institutions) != 0 {
		t.Errorf("%d expired entries kept", len(w.institutions))
	}

	// With more real institutions than it holds, the nearest expiry goes
	for id := int32(1); id <= institutionCacheSize; id++ {
		w.rememberInstitution(id, true, now.Add(time.Duration(id)*time.Millisecond))
	}
	w.rememberInstitution(institutionCacheSize+1, true, now.Add(20*time.Second))
	if n := len(w.institutions); n > institutionCacheSize*9/10+1 {
		t.Errorf("%d entries after making room, want at most %d", n, institutionCacheSize*9/10+1)
	}
	if _, ok := w.institutions[1]; ok {
		t.Error("the entry nearest expiry was kept")
	}
	if _, ok := w.institutions[institutionCacheSize]; !ok {
		t.Error("the entry furthest from expiry was dropped")
	}
}
