// Package sqldb is the backend's only contact with the Postgres driver. A DB is either the pool or one
// transaction; repositories run on whichever they are given and never begin or commit themselves
// (transactions belong to the usecase, through internal/platform/persistence).
package sqldb

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is the repositories' "no such row"; nothing above them sees pgx.ErrNoRows.
var ErrNotFound = errors.New("sqldb: not found")

// ErrNoTransaction is returned by WithTransaction on a handle that is already a transaction.
var ErrNoTransaction = errors.New("sqldb: nested transaction")

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB is a database handle: the pool, or a transaction begun from it.
type DB struct {
	pool *pgxpool.Pool
	q    querier
	tx   bool
}

// Open connects a pool and checks it with a ping.
func Open(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("sqldb: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("sqldb: ping: %w", err)
	}
	return &DB{pool: pool, q: pool}, nil
}

func (db *DB) Close() {
	if !db.tx {
		db.pool.Close()
	}
}

func (db *DB) InTransaction() bool { return db.tx }

func (db *DB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return db.q.Exec(ctx, sql, args...)
}

func (db *DB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return db.q.Query(ctx, sql, args...)
}

func (db *DB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return db.q.QueryRow(ctx, sql, args...)
}

// WithTransaction runs fn on a transaction: commit on nil, rollback on an error (returned unchanged)
// or a panic (re-raised after the rollback).
func (db *DB) WithTransaction(ctx context.Context, fn func(tx *DB) error) (err error) {
	if db.tx {
		return ErrNoTransaction
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("sqldb: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()
	if err = fn(&DB{pool: db.pool, q: tx, tx: true}); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("sqldb: commit: %w", err)
	}
	return nil
}

// One runs a query expected to return one row and scans it by column name into T.
func One[T any](ctx context.Context, db *DB, sql string, args ...any) (T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// All runs a query and scans every row by column name into T (an empty slice, never nil).
func All[T any](ctx context.Context, db *DB, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

// Scalar runs a query returning one value in one row.
func Scalar[T any](ctx context.Context, db *DB, sql string, args ...any) (T, error) {
	var v T
	err := db.QueryRow(ctx, sql, args...).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// IsUniqueViolation reports whether err is a unique-constraint violation, optionally of one constraint.
func IsUniqueViolation(err error, constraint ...string) bool {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return false
	}
	return len(constraint) == 0 || pg.ConstraintName == constraint[0]
}
