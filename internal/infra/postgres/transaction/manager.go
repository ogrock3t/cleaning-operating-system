package transaction

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Manager struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Manager {
	return &Manager{pool: pool}
}

func (m *Manager) WithinTransaction(ctx context.Context, run func(context.Context) error) error {
	if _, ok := ctx.Value(m).(pgx.Tx); ok {
		return run(ctx)
	}
	return pgx.BeginFunc(ctx, m.pool, func(tx pgx.Tx) error {
		return run(context.WithValue(ctx, m, tx))
	})
}

func (m *Manager) Executor(ctx context.Context) Executor {
	if tx, ok := ctx.Value(m).(pgx.Tx); ok {
		return tx
	}
	return m.pool
}
