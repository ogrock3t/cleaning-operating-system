package bootstrap

import (
	"context"
	"time"
)

type Repository interface {
	EnsureAdministrator(ctx context.Context, login, passwordHash string) error
	EnsureDemo(ctx context.Context, passwordHash, adminPasswordHash string, cleanerOnly bool, startsAt, endsAt time.Time) error
}

type Transactions interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
