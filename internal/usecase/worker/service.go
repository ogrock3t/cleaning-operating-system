package worker

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrShift    = errors.New("shift not active")
	ErrStale    = errors.New("assignment closed")
	ErrExpired  = errors.New("assignment response expired")
)

const (
	taskTopic        = "cleanops.tasks.v1"
	workerTopic      = "cleanops.workers.v1"
	DispatchConsumer = "cleanops-dispatch-v1"
)

type Service struct {
	repo        Repository
	outbox      Outbox
	buildings   BuildingHours
	tx          Transactions
	clock       func() time.Time
	demoEnabled bool
}

func New(repo Repository, outbox Outbox, buildings BuildingHours, tx Transactions, clock func() time.Time, demoEnabled bool) *Service {
	return &Service{repo: repo, outbox: outbox, buildings: buildings, tx: tx, clock: clock, demoEnabled: demoEnabled}
}

func (s *Service) isDemoCleaner(userID, buildingID uuid.UUID) bool {
	return s.demoEnabled && userID == demo.CleanerID() && buildingID == demo.BuildingID()
}

func (s *Service) now() time.Time { return s.clock().UTC().Truncate(time.Microsecond) }

func (s *Service) withinBuilding(ctx context.Context, building uuid.UUID, run func(context.Context) error) error {
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.LockBuilding(ctx, building); err != nil {
			return err
		}
		return run(ctx)
	})
}

func (s *Service) publish(ctx context.Context, topic, entity, name string, id uuid.UUID, version int64, at time.Time, data any) error {
	eventID, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	return s.outbox.Save(ctx, topic, model.Event{
		SchemaVersion: 1, ID: eventID, Type: name, EntityType: entity, EntityID: id,
		EntityVersion: version, OccurredAt: at, Data: data,
	})
}

func (s *Service) workerAvailable(ctx context.Context, shift model.Shift, cause string, at time.Time) error {
	version, err := s.repo.BumpAvailabilityVersion(ctx, shift.UserID)
	if err != nil {
		return err
	}
	return s.publish(ctx, workerTopic, "worker", "worker.available", shift.UserID, version, at, map[string]any{
		"building_id": shift.BuildingID, "shift_id": shift.ID, "cause": cause,
	})
}

func (s *Service) Notifications(ctx context.Context, userID uuid.UUID, unread bool, offset, limit int) (model.Inbox, error) {
	return s.repo.Notifications(ctx, userID, unread, offset, limit)
}

func (s *Service) ReadNotification(ctx context.Context, userID, id uuid.UUID) error {
	found, err := s.repo.ReadNotification(ctx, userID, id, s.now())
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	return nil
}
