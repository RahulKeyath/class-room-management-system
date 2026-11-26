// Package tenant carries the institution a request acts for down to
// PostgreSQL, where row-level security (migration 00013) limits every tenant
// table to that institution's rows.
//
// The API's pool is configured with ConfigurePool, so whenever a connection is
// taken from it the connection's session settings are made to match the
// context it was taken with:
//
//   - WithInstitution(ctx, id): app.current_institution_id = id
//   - System(ctx): app.bypass_rls = on, for startup seeding that spans institutions
//   - neither: both cleared, so tenant tables read as empty (fail closed)
//
// The auth middleware puts the token's institution in every authenticated
// request's context, so handlers and services need do nothing more. Code that
// learns its institution partway through a transaction (registering one)
// calls SetLocal.
//
// These settings are only ever written at session level by the pool hook. Do
// not set them on a pooled connection by other means: the hook remembers what
// each connection holds and skips the round trip when nothing would change.
package tenant

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	institutionSetting = "app.current_institution_id"
	bypassSetting      = "app.bypass_rls"
)

type ctxKey struct{}

type scope struct {
	institutionID int32
	system        bool
}

// WithInstitution scopes ctx, and every connection taken with it, to one institution.
func WithInstitution(ctx context.Context, institutionID int32) context.Context {
	return context.WithValue(ctx, ctxKey{}, scope{institutionID: institutionID})
}

// System lets ctx reach every institution's rows. It is for startup seeding
// and maintenance; request handlers never use it.
func System(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, scope{system: true})
}

// InstitutionFrom returns the institution ctx is scoped to.
func InstitutionFrom(ctx context.Context) (int32, bool) {
	s, ok := ctx.Value(ctxKey{}).(scope)
	if !ok || s.system || s.institutionID <= 0 {
		return 0, false
	}
	return s.institutionID, true
}

// settings is what a connection's session holds.
type settings struct {
	institution string
	bypass      string
}

func settingsFor(ctx context.Context) settings {
	s, _ := ctx.Value(ctxKey{}).(scope)
	switch {
	case s.system:
		return settings{bypass: "on"}
	case s.institutionID > 0:
		return settings{institution: strconv.FormatInt(int64(s.institutionID), 10)}
	default:
		return settings{}
	}
}

// ConfigurePool makes every connection taken from the pool carry the
// institution of the context it is taken with.
func ConfigurePool(cfg *pgxpool.Config) {
	var held sync.Map // *pgx.Conn -> settings

	prepare := cfg.PrepareConn
	cfg.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		if prepare != nil {
			if ok, err := prepare(ctx, conn); !ok || err != nil {
				return ok, err
			}
		}
		want := settingsFor(ctx)
		if have, ok := held.Load(conn); ok && have.(settings) == want {
			return true, nil
		}
		if _, err := conn.Exec(ctx, `SELECT set_config($1, $2, false), set_config($3, $4, false)`,
			institutionSetting, want.institution, bypassSetting, want.bypass); err != nil {
			// The connection's state is unknown now, so it is not reused
			held.Delete(conn)
			return false, fmt.Errorf("failed to set tenant on connection: %w", err)
		}
		held.Store(conn, want)
		return true, nil
	}

	beforeClose := cfg.BeforeClose
	cfg.BeforeClose = func(conn *pgx.Conn) {
		held.Delete(conn)
		if beforeClose != nil {
			beforeClose(conn)
		}
	}
}

// SetLocal scopes the rest of tx to one institution; it ends with the transaction.
func SetLocal(ctx context.Context, tx pgx.Tx, institutionID int32) error {
	if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true), set_config($3, '', true)`,
		institutionSetting, strconv.FormatInt(int64(institutionID), 10), bypassSetting); err != nil {
		return fmt.Errorf("failed to scope transaction to institution %d: %w", institutionID, err)
	}
	return nil
}

// WithTenantTx runs fn in a transaction scoped to one institution, committing
// when fn succeeds and rolling back otherwise.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, institutionID int32, fn func(pgx.Tx) error) error {
	ctx = WithInstitution(ctx, institutionID)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// The pool hook has done this already; it is repeated for pools without one
	if err := SetLocal(ctx, tx, institutionID); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
