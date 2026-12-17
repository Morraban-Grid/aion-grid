package database

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is what a query needs: the pool or a transaction.
type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type (
	txKey    struct{}
	hooksKey struct{}
)

// hooks are the functions that wait for the commit of one transaction.
type hooks struct{ fns []func() }

// InTransaction runs fn in one transaction, carried by the context it receives (ADR-0091). It
// commits when fn succeeds and rolls back otherwise. A call inside a transaction joins it. The functions
// of AfterCommit run once the outermost call has committed.
func InTransaction(ctx context.Context, pool *pgxpool.Pool, fn func(context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	waiting := &hooks{}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		return fn(context.WithValue(context.WithValue(ctx, txKey{}, tx), hooksKey{}, waiting))
	})
	if err != nil {
		return err
	}
	for _, run := range waiting.fns {
		run()
	}
	return nil
}

// AfterCommit runs fn when the transaction of the context commits, and never when it rolls back. Without a
// transaction it runs fn at once (ADR-0123).
func AfterCommit(ctx context.Context, fn func()) {
	if waiting, ok := ctx.Value(hooksKey{}).(*hooks); ok {
		waiting.fns = append(waiting.fns, fn)
		return
	}
	fn()
}

// Conn returns the transaction of the context, or the pool when there is none.
func Conn(ctx context.Context, pool *pgxpool.Pool) Querier {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return tx
	}
	return pool
}
