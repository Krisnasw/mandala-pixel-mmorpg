// Package persistence is the only place a transaction begins. A usecase declares the repositories one
// operation needs as an interface R in its ports.go; the wiring gives a Provider[R] a bind function that
// builds R from a handle (the pool, or the transaction inside Transact). So usecases depend on their own
// small interfaces and are tested with fakes, while repositories never begin or commit.
//
// No network call, sleep or channel wait belongs inside a Transact callback: it holds row locks.
package persistence

import (
	"context"
	"errors"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// ErrNestedTransact: Postgres has no nested transactions, and a second one would commit on its own even
// when the outer one rolls back. Use the repositories the outer callback already has.
var ErrNestedTransact = errors.New("persistence: Transact inside Transact")

type Provider[R any] struct {
	db   *sqldb.DB
	bind func(*sqldb.DB) R
}

func NewProvider[R any](db *sqldb.DB, bind func(*sqldb.DB) R) (*Provider[R], error) {
	switch {
	case db == nil:
		return nil, errors.New("persistence: database handle is required")
	case db.InTransaction():
		return nil, errors.New("persistence: provider needs the pool, not a transaction")
	case bind == nil:
		return nil, errors.New("persistence: bind function is required")
	}
	return &Provider[R]{db: db, bind: bind}, nil
}

// Repositories returns R bound to the pool, for reads and single-statement writes.
func (p *Provider[R]) Repositories() R { return p.bind(p.db) }

// Transact runs fn in one transaction with R bound to it. Pass on the ctx fn receives: a Transact
// called with it is refused with ErrNestedTransact.
func (p *Provider[R]) Transact(ctx context.Context, fn func(ctx context.Context, tx R) error) error {
	if fn == nil {
		return errors.New("persistence: Transact needs a function")
	}
	if ctx.Value(transactKey{}) != nil {
		return ErrNestedTransact
	}
	return p.db.WithTransaction(ctx, func(tx *sqldb.DB) error {
		return fn(context.WithValue(ctx, transactKey{}, true), p.bind(tx))
	})
}

type transactKey struct{}
