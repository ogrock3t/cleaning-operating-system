package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

type Repository struct {
	tx *transaction.Manager
}

func New(tx *transaction.Manager) *Repository {
	return &Repository{tx: tx}
}

func (r *Repository) Save(ctx context.Context, topic string, event model.Event) error {
	envelope, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode outbox event: %w", err)
	}
	if err := sqlc.New(r.tx.Executor(ctx)).InsertOutboxEvent(ctx, sqlc.InsertOutboxEventParams{
		EventID: pgtype.UUID{Bytes: event.ID, Valid: true}, EntityID: pgtype.UUID{Bytes: event.EntityID, Valid: true},
		Topic: topic, Envelope: envelope, CreatedAt: pgtype.Timestamptz{Time: event.OccurredAt, Valid: true},
	}); err != nil {
		return fmt.Errorf("save outbox event: %w", err)
	}
	return nil
}
