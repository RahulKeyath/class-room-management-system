// Package dbx holds helpers the services share for running their reads.
package dbx

import (
	"context"

	"golang.org/x/sync/errgroup"
)

// Group runs a set of independent reads. On the pool they run side by side,
// each on its own connection. Bound to a transaction (serial), they run one
// after another, since a transaction's single connection runs one query at a
// time; after the first failure the rest are skipped.
type Group struct {
	g      *errgroup.Group
	serial bool
	err    error
}

// NewGroup returns a Group and the context its reads run with, as
// errgroup.WithContext does.
func NewGroup(ctx context.Context, serial bool) (*Group, context.Context) {
	if serial {
		return &Group{serial: true}, ctx
	}
	g, gctx := errgroup.WithContext(ctx)
	return &Group{g: g}, gctx
}

// Go runs fn: in a new goroutine on the pool, at once when serial.
func (g *Group) Go(fn func() error) {
	if !g.serial {
		g.g.Go(fn)
		return
	}
	if g.err == nil {
		g.err = fn()
	}
}

// Wait returns the first error of the reads, once all have finished.
func (g *Group) Wait() error {
	if !g.serial {
		return g.g.Wait()
	}
	return g.err
}
