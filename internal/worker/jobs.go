package worker

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/outbox"
	pushusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/push"
	dispatch "github.com/ogrock3t/cleaning-operating-system/internal/usecase/worker"
)

type Jobs struct {
	pushes             *pushusecase.Service
	tx                 *transaction.Manager
	outbox             *outbox.Repository
	producer, consumer *kgo.Client
	dispatch           *dispatch.Service
	refillDemo         func(context.Context) error
	logger             *slog.Logger
}

func New(tx *transaction.Manager, repo *outbox.Repository, producer, consumer *kgo.Client, service *dispatch.Service, refillDemo func(context.Context) error, logger *slog.Logger, pushes *pushusecase.Service) *Jobs {
	return &Jobs{tx: tx, outbox: repo, producer: producer, consumer: consumer, dispatch: service, refillDemo: refillDemo, logger: logger, pushes: pushes}
}

func (j *Jobs) Relay(ctx context.Context) {
	for ctx.Err() == nil {
		published := false
		run, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := j.tx.WithinTransaction(run, func(ctx context.Context) error {
			event, found, err := j.outbox.Next(ctx)
			if err != nil || !found {
				return err
			}
			record := &kgo.Record{Topic: event.Topic, Key: []byte(event.Key.String()), Value: event.Envelope}
			if err := j.producer.ProduceSync(ctx, record).FirstErr(); err != nil {
				return err
			}
			published = true
			return j.outbox.Published(ctx, event.ID)
		})
		cancel()
		switch {
		case err != nil:
			if ctx.Err() == nil {
				j.logger.Warn("outbox publish failed", "error", err)
			}
			pause(ctx, time.Second)
		case !published:
			pause(ctx, 300*time.Millisecond)
		}
	}
}

func (j *Jobs) Consume(ctx context.Context) {
	for ctx.Err() == nil {
		fetches := j.consumer.PollRecords(ctx, 1)
		if ctx.Err() != nil {
			break
		}
		if err := fetches.Err(); err != nil {
			j.logger.Warn("dispatch poll failed", "error", err)
		}
		fetches.EachRecord(func(record *kgo.Record) {
			for ctx.Err() == nil {
				if err := j.handle(ctx, record); err != nil {
					j.logger.Warn("dispatch event failed", "error", err)
					pause(ctx, time.Second)
					continue
				}
				if err := j.consumer.CommitRecords(ctx, record); err != nil {
					if ctx.Err() == nil {
						j.logger.Warn("dispatch commit failed", "error", err)
					}
				}
				break
			}
		})
		j.consumer.AllowRebalance()
	}
	j.consumer.AllowRebalance()
}

func (j *Jobs) handle(ctx context.Context, record *kgo.Record) error {
	var event struct {
		ID   uuid.UUID `json:"event_id"`
		Type string    `json:"type"`
		Data struct {
			BuildingID uuid.UUID `json:"building_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(record.Value, &event); err != nil {
		j.logger.Warn("invalid dispatch event", "topic", record.Topic, "offset", record.Offset)
		return nil
	}
	if j.pushes != nil {
		if err := j.pushes.HandleEvent(ctx, record.Value); err != nil {
			return err
		}
	}
	switch event.Type {
	case "task.completed":
		if j.refillDemo != nil && event.Data.BuildingID == demo.BuildingID() {
			run, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return j.refillDemo(run)
		}
	}
	return nil
}

func (j *Jobs) Schedule(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var refill <-chan time.Time
	if j.refillDemo != nil {
		demoTicker := time.NewTicker(10 * time.Second)
		defer demoTicker.Stop()
		refill = demoTicker.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-refill:
			run, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := j.refillDemo(run)
			cancel()
			if err != nil && ctx.Err() == nil {
				j.logger.Warn("demo refill failed", "error", err)
			}
		case <-ticker.C:
			run, cancel := context.WithTimeout(ctx, 8*time.Second)
			err := j.dispatch.Maintain(run)
			cancel()
			if err != nil && ctx.Err() == nil {
				j.logger.Warn("assignment maintenance failed", "error", err)
			}
		}
	}
}

func pause(ctx context.Context, duration time.Duration) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
