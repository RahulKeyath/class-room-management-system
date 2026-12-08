package tenant

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// openPools returns the owner pool (fixtures) and a one-connection pool that
// acts as crm_app with the tenant hook, so every acquire reuses the same
// connection and any state left behind would show.
func openPools(t *testing.T) (owner, app *pgxpool.Pool) {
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
	defer sqlDB.Close()
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cfg.MaxConns = 1
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE crm_app")
		return err
	}
	ConfigurePool(cfg)
	app, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect as crm_app: %v", err)
	}
	t.Cleanup(app.Close)
	return owner, app
}

func newInstitution(t *testing.T, owner *pgxpool.Pool) int32 {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("rls%d", time.Now().UnixNano())
	var id int32
	if err := owner.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'University', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test").Scan(&id); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() {
		if _, err := owner.Exec(context.Background(), "DELETE FROM institutions WHERE id = $1", id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, name := range []string{"Alpha", "Beta"} {
		if _, err := owner.Exec(ctx, "INSERT INTO departments (institution_id, name) VALUES ($1, $2)", id, name); err != nil {
			t.Fatalf("fixture department: %v", err)
		}
	}
	return id
}

func countDepartments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, institutions ...int32) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM departments WHERE institution_id = ANY($1)", institutions).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestPoolScopesEveryAcquireToItsContext(t *testing.T) {
	owner, app := openPools(t)
	a, b := newInstitution(t, owner), newInstitution(t, owner)
	bg := context.Background()

	// Alternating tenants on the one connection: each acquire sees its own rows only
	for i := 0; i < 3; i++ {
		if got := countDepartments(t, WithInstitution(bg, a), app, a, b); got != 2 {
			t.Fatalf("round %d: tenant A sees %d departments, want 2", i, got)
		}
		if got := countDepartments(t, WithInstitution(bg, b), app, a, b); got != 2 {
			t.Fatalf("round %d: tenant B sees %d departments, want 2", i, got)
		}
		// No institution in the context: nothing, even right after a tenant used the connection
		if got := countDepartments(t, bg, app, a, b); got != 0 {
			t.Fatalf("round %d: unscoped context sees %d departments, want 0", i, got)
		}
		// System contexts see across institutions, and leave nothing behind either
		if got := countDepartments(t, System(bg), app, a, b); got != 4 {
			t.Fatalf("round %d: system context sees %d departments, want 4", i, got)
		}
	}
	if got := countDepartments(t, bg, app, a, b); got != 0 {
		t.Fatalf("bypass leaked to an unscoped context: %d departments", got)
	}
}

func TestPolicyRefusesCrossTenantWrites(t *testing.T) {
	owner, app := openPools(t)
	a, b := newInstitution(t, owner), newInstitution(t, owner)
	ctx := WithInstitution(context.Background(), a)

	_, err := app.Exec(ctx, "INSERT INTO departments (institution_id, name) VALUES ($1, 'Hijack')", b)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("insert into another institution: err = %v, want a row-level security violation", err)
	}
	tag, err := app.Exec(ctx, "UPDATE departments SET name = name || '!' WHERE institution_id = $1", b)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("update of another institution touched %d rows, %v", tag.RowsAffected(), err)
	}
	tag, err = app.Exec(ctx, "DELETE FROM departments WHERE institution_id = $1", b)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("delete of another institution touched %d rows, %v", tag.RowsAffected(), err)
	}
	if got := countDepartments(t, System(context.Background()), owner, b); got != 2 {
		t.Fatalf("B has %d departments after A's attempts, want 2", got)
	}
}

func TestSetLocalEndsWithTheTransaction(t *testing.T) {
	owner, app := openPools(t)
	a := newInstitution(t, owner)
	bg := context.Background()

	tx, err := app.Begin(bg)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	var before, during int
	if err := tx.QueryRow(bg, "SELECT COUNT(*) FROM departments WHERE institution_id = $1", a).Scan(&before); err != nil {
		t.Fatalf("count: %v", err)
	}
	if err := SetLocal(bg, tx, a); err != nil {
		t.Fatalf("set local: %v", err)
	}
	if err := tx.QueryRow(bg, "SELECT COUNT(*) FROM departments WHERE institution_id = $1", a).Scan(&during); err != nil {
		t.Fatalf("count: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if before != 0 || during != 2 {
		t.Fatalf("before = %d, during = %d; want 0 and 2", before, during)
	}
	if got := countDepartments(t, bg, app, a); got != 0 {
		t.Fatalf("SetLocal outlived its transaction: %d departments", got)
	}

	if err := WithTenantTx(bg, app, a, func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, "INSERT INTO departments (institution_id, name) VALUES ($1, 'Gamma')", a)
		return err
	}); err != nil {
		t.Fatalf("WithTenantTx: %v", err)
	}
	if got := countDepartments(t, WithInstitution(bg, a), app, a); got != 3 {
		t.Fatalf("after WithTenantTx A has %d departments, want 3", got)
	}
}

func TestLoginLookupCrossesTenantsAlone(t *testing.T) {
	owner, app := openPools(t)
	a, b := newInstitution(t, owner), newInstitution(t, owner)
	bg := context.Background()
	email := fmt.Sprintf("login%d@b.test", time.Now().UnixNano())
	if _, err := owner.Exec(bg, "INSERT INTO users (institution_id, email, full_name, role) VALUES ($1, $2, 'B User', 'teacher')", b, email); err != nil {
		t.Fatalf("fixture user: %v", err)
	}
	t.Cleanup(func() { _, _ = owner.Exec(bg, "DELETE FROM users WHERE email = $1", email) })

	// Definer rights and a fixed search_path (as hardened in 00015), so the
	// lookup does not depend on the caller's
	var definer bool
	var config []string
	if err := owner.QueryRow(bg, `
		SELECT prosecdef, proconfig FROM pg_proc
		WHERE oid = 'auth_lookup_user_by_institution_email(integer,text)'::regprocedure`).Scan(&definer, &config); err != nil {
		t.Fatalf("inspect function: %v", err)
	}
	if !definer || !slices.Contains(config, "search_path=public, pg_temp") || !slices.Contains(config, "app.bypass_rls=on") {
		t.Fatalf("auth_lookup_user_by_institution_email: security definer %v, settings %q", definer, config)
	}
	// The unscoped lookup is gone, so nothing can look an account up without naming its institution
	var unscoped *string
	if err := owner.QueryRow(bg, "SELECT to_regprocedure('auth_lookup_user_by_email(text)')::TEXT").Scan(&unscoped); err != nil || unscoped != nil {
		t.Fatalf("auth_lookup_user_by_email still exists: %v, %v", unscoped, err)
	}

	// Scoped to A (or to nothing), the account is found by the lookup function only,
	// and only when the lookup names B
	for name, ctx := range map[string]context.Context{"tenant A": WithInstitution(bg, a), "unscoped": bg} {
		var direct int
		if err := app.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE email = $1", email).Scan(&direct); err != nil || direct != 0 {
			t.Fatalf("%s: direct read found %d, %v", name, direct, err)
		}
		var inA int
		if err := app.QueryRow(ctx, "SELECT COUNT(*) FROM auth_lookup_user_by_institution_email($1, $2)", a, email).Scan(&inA); err != nil || inA != 0 {
			t.Fatalf("%s: lookup in A found %d, %v", name, inA, err)
		}
		var institution int32
		// Case and surrounding spaces do not matter
		if err := app.QueryRow(ctx, "SELECT institution_id FROM auth_lookup_user_by_institution_email($1, $2)", b, " "+strings.ToUpper(email)+" ").Scan(&institution); err != nil || institution != b {
			t.Fatalf("%s: lookup in B = %d, %v", name, institution, err)
		}
		// The bypass ended with the call
		var bypass string
		if err := app.QueryRow(ctx, "SELECT COALESCE(current_setting('app.bypass_rls', true), '')").Scan(&bypass); err != nil || bypass != "" {
			t.Fatalf("%s: bypass after lookup = %q, %v", name, bypass, err)
		}
		if err := app.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE email = $1", email).Scan(&direct); err != nil || direct != 0 {
			t.Fatalf("%s: direct read after lookup found %d, %v", name, direct, err)
		}
	}
}

func TestEmailsAreUniquePerInstitution(t *testing.T) {
	owner, _ := openPools(t)
	a, b := newInstitution(t, owner), newInstitution(t, owner)
	bg := context.Background()
	email := fmt.Sprintf("shared%d@family.test", time.Now().UnixNano())
	t.Cleanup(func() { _, _ = owner.Exec(bg, "DELETE FROM users WHERE LOWER(email) = $1", email) })
	insert := func(institution int32, address string) error {
		_, err := owner.Exec(bg, "INSERT INTO users (institution_id, email, full_name, role) VALUES ($1, $2, 'Shared', 'parent')", institution, address)
		return err
	}

	// One address, an account at each institution
	if err := insert(a, email); err != nil {
		t.Fatalf("account at A: %v", err)
	}
	if err := insert(b, email); err != nil {
		t.Fatalf("account at B with the same email: %v", err)
	}
	// But only one per institution, whatever the case
	for _, dup := range []string{email, strings.ToUpper(email)} {
		var pgErr *pgconn.PgError
		if err := insert(a, dup); !errors.As(err, &pgErr) || pgErr.Code != "23505" {
			t.Fatalf("second account at A as %q: %v, want a unique violation", dup, err)
		}
	}
}

func TestInstitutionFrom(t *testing.T) {
	bg := context.Background()
	if id, ok := InstitutionFrom(WithInstitution(bg, 7)); !ok || id != 7 {
		t.Errorf("WithInstitution: %d, %v", id, ok)
	}
	if _, ok := InstitutionFrom(System(bg)); ok {
		t.Error("a system context names an institution")
	}
	if _, ok := InstitutionFrom(bg); ok {
		t.Error("a plain context names an institution")
	}
	if got := settingsFor(WithInstitution(bg, 0)); got != (settings{}) {
		t.Errorf("institution 0 sets %+v", got)
	}
}
