package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

type Pending struct {
	ID       uuid.UUID
	Key      uuid.UUID
	Topic    string
	Envelope []byte
}

func (r *Repository) Next(ctx context.Context) (Pending, bool, error) {
	var p Pending
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		SELECT event_id,entity_id,topic,envelope FROM outbox_events WHERE published_at IS NULL
		ORDER BY created_at,event_id LIMIT 1 FOR UPDATE`).Scan(&p.ID, &p.Key, &p.Topic, &p.Envelope)
	if errors.Is(err, pgx.ErrNoRows) {
		return Pending{}, false, nil
	}
	return p, err == nil, err
}

func (r *Repository) Published(ctx context.Context, id uuid.UUID) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE outbox_events SET published_at=clock_timestamp() WHERE event_id=$1", id)
	return err
}
