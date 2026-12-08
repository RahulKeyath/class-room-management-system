package account

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

func TestMoves(t *testing.T) {
	cases := []struct {
		current, target string
		reactivate      bool
		want            bool
	}{
		// Already there
		{Active, Active, false, false},
		{Active, Active, true, false},
		{Inactive, Inactive, false, false},
		{Inactive, Inactive, true, false},
		// Deactivating needs no leave
		{Active, Inactive, false, true},
		{Active, Inactive, true, true},
		// Reactivating only when asked (an update, not an onboarding)
		{Inactive, Active, false, false},
		{Inactive, Active, true, true},
		// An operator's status is never lifted or replaced
		{"suspended", Active, true, false},
		{"suspended", Active, false, false},
		{"suspended", Inactive, true, false},
		{"suspended", Inactive, false, false},
		{"", Active, true, false},
	}
	for _, c := range cases {
		if got := moves(c.current, c.target, c.reactivate); got != c.want {
			t.Errorf("moves(%q, %q, reactivate=%v) = %v, want %v", c.current, c.target, c.reactivate, got, c.want)
		}
	}
}

// The tests below run against TEST_DATABASE_URL as its owner, which row-level
// security does not bind: Plan and Apply always run inside a caller's
// transaction, already scoped to the institution.

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	goose.SetBaseFS(schema.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB.Close()
	return pool
}

var fixtureSeq atomic.Int64

// newInstitution is a throwaway institution, removed with its accounts.
func newInstitution(t *testing.T, pool *pgxpool.Pool) int32 {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("acct%d-%d", time.Now().UnixNano(), fixtureSeq.Add(1))
	var id int32
	if err := pool.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test").Scan(&id); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		// Accounts name their role with ON DELETE RESTRICT, so they go first
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE institution_id = $1`, id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM institutions WHERE id = $1`, id); err != nil {
			t.Errorf("cleanup institution: %v", err)
		}
	})
	return id
}

// newAccount is an account of the institution in status, holding the
// institution's role with roleSlug ("" for none).
func newAccount(t *testing.T, pool *pgxpool.Pool, institutionID int32, status, roleSlug string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO users (institution_id, full_name, email, role, role_id, status)
		VALUES ($1, 'Test Account', $2, COALESCE(NULLIF($3::TEXT, ''), 'staff'),
		        (SELECT r.id FROM roles r WHERE r.institution_id = $1 AND r.slug = $3::TEXT), $4)
		RETURNING id`,
		institutionID, fmt.Sprintf("a%d@acct.test", fixtureSeq.Add(1)), roleSlug, status).Scan(&id); err != nil {
		t.Fatalf("fixture account: %v", err)
	}
	return id
}

func accountState(t *testing.T, pool *pgxpool.Pool, userID int64) (status string, tokenVersion int32) {
	t.Helper()
	if err := pool.QueryRow(context.Background(),
		`SELECT status, token_version FROM users WHERE id = $1`, userID).Scan(&status, &tokenVersion); err != nil {
		t.Fatalf("read account: %v", err)
	}
	return status, tokenVersion
}

func TestPlan(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	q := db.New(pool)
	school := newInstitution(t, pool)

	cases := []struct {
		name       string
		from, to   string
		reactivate bool
		changes    bool
	}{
		{"active stays active", Active, Active, true, false},
		{"inactive stays inactive", Inactive, Inactive, false, false},
		{"deactivates", Active, Inactive, false, true},
		{"onboarding never reactivates", Inactive, Active, false, false},
		{"an update reactivates", Inactive, Active, true, true},
		{"a suspension is never lifted", "suspended", Active, true, false},
		{"a suspension is never replaced", "suspended", Inactive, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			userID := newAccount(t, pool, school, c.from, "")
			change, err := Plan(ctx, q, school, userID, c.to, c.reactivate)
			if err != nil {
				t.Fatalf("Plan: %v", err)
			}
			if change.Changes != c.changes || change.Status != c.to || change.Account.ID != userID {
				t.Errorf("Plan = {Changes: %v, Status: %q, Account: %d}, want {%v, %q, %d}",
					change.Changes, change.Status, change.Account.ID, c.changes, c.to, userID)
			}
		})
	}

	t.Run("refuses an account of another institution", func(t *testing.T) {
		other := newInstitution(t, pool)
		userID := newAccount(t, pool, other, Active, "")
		if _, err := Plan(ctx, q, school, userID, Inactive, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Plan = %v, want ErrNotFound", err)
		}
		if status, _ := accountState(t, pool, userID); status != Active {
			t.Errorf("the other institution's account is %q, want it untouched", status)
		}
	})

	t.Run("refuses a missing account", func(t *testing.T) {
		var missing int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 1000 FROM users`).Scan(&missing); err != nil {
			t.Fatalf("max id: %v", err)
		}
		if _, err := Plan(ctx, q, school, missing, Inactive, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Plan = %v, want ErrNotFound", err)
		}
	})
}

// apply plans and applies a move within one transaction, as callers do.
func apply(t *testing.T, pool *pgxpool.Pool, institutionID int32, userID int64, status string, reactivate, tokensRevoked bool) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	change, err := Plan(ctx, q, institutionID, userID, status, reactivate)
	if err != nil {
		return err
	}
	if err := Apply(ctx, q, institutionID, change, tokensRevoked); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return nil
}

func TestApply(t *testing.T) {
	pool := testPool(t)
	school := newInstitution(t, pool)

	t.Run("deactivating revokes the account's tokens", func(t *testing.T) {
		userID := newAccount(t, pool, school, Active, "")
		_, before := accountState(t, pool, userID)
		if err := apply(t, pool, school, userID, Inactive, false, false); err != nil {
			t.Fatalf("apply: %v", err)
		}
		status, after := accountState(t, pool, userID)
		if status != Inactive || after != before+1 {
			t.Errorf("account is %q at token version %d, want %q at %d", status, after, Inactive, before+1)
		}
	})

	t.Run("leaves tokens revoked already alone", func(t *testing.T) {
		userID := newAccount(t, pool, school, Active, "")
		_, before := accountState(t, pool, userID)
		if err := apply(t, pool, school, userID, Inactive, false, true); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if status, after := accountState(t, pool, userID); status != Inactive || after != before {
			t.Errorf("account is %q at token version %d, want %q at %d", status, after, Inactive, before)
		}
	})

	t.Run("reactivating keeps the tokens' version", func(t *testing.T) {
		userID := newAccount(t, pool, school, Inactive, "")
		_, before := accountState(t, pool, userID)
		if err := apply(t, pool, school, userID, Active, true, false); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if status, after := accountState(t, pool, userID); status != Active || after != before {
			t.Errorf("account is %q at token version %d, want %q at %d", status, after, Active, before)
		}
	})

	t.Run("does nothing without a change", func(t *testing.T) {
		userID := newAccount(t, pool, school, "suspended", "")
		_, before := accountState(t, pool, userID)
		if err := apply(t, pool, school, userID, Active, true, false); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if status, after := accountState(t, pool, userID); status != "suspended" || after != before {
			t.Errorf("account is %q at token version %d, want it untouched", status, after)
		}
	})
}

func TestApplyKeepsARoleManager(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	// The default roles grant from the platform's permission catalog
	if err := role.NewService(pool).SeedPermissions(ctx); err != nil {
		t.Fatalf("seed permissions: %v", err)
	}
	school := newInstitution(t, pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := role.NewService(pool).SeedInstitutionRoles(ctx, tx, school); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("seed roles: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit roles: %v", err)
	}

	// The admin role manages roles; one active admin is the last
	admin := newAccount(t, pool, school, Active, "admin")
	if err := apply(t, pool, school, admin, Inactive, false, false); !errors.Is(err, ErrLastRoleAdmin) {
		t.Fatalf("deactivating the last role manager = %v, want ErrLastRoleAdmin", err)
	}
	if status, _ := accountState(t, pool, admin); status != Active {
		t.Errorf("the last role manager is %q, want them still active", status)
	}

	// With another, either may go
	newAccount(t, pool, school, Active, "admin")
	if err := apply(t, pool, school, admin, Inactive, false, false); err != nil {
		t.Fatalf("deactivating one of two role managers: %v", err)
	}
	if status, _ := accountState(t, pool, admin); status != Inactive {
		t.Errorf("account is %q, want %q", status, Inactive)
	}
}
