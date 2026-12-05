package worker

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Repository interface {
	LockBuilding(context.Context, uuid.UUID) error
	CurrentShift(context.Context, uuid.UUID, uuid.UUID, time.Time) (*model.Shift, error)
	Shift(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*model.Shift, error)
	StartShift(context.Context, uuid.UUID, time.Time) error
	CreateDemoShift(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) (*model.Shift, error)
	DemoQueue(context.Context, uuid.UUID, []uuid.UUID) ([]model.WorkerTask, error)
	ExpiredDemoOffers(context.Context, uuid.UUID, []uuid.UUID, time.Time) ([]model.Assignment, error)
	RequeueDemoTask(context.Context, uuid.UUID) (version int64, cycle int, err error)
	EndShift(context.Context, uuid.UUID, time.Time) error
	SetAvailable(context.Context, uuid.UUID, bool) error
	BumpAvailabilityVersion(context.Context, uuid.UUID) (int64, error)
	ExpiredShifts(context.Context, uuid.UUID, time.Time) ([]model.Shift, error)
	CurrentAssignment(context.Context, uuid.UUID) (*model.Assignment, error)
	LockAssignment(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*model.Assignment, error)
	AcceptAssignment(context.Context, uuid.UUID, time.Time) error
	CloseAssignment(context.Context, uuid.UUID, string, time.Time) error
	UpdateTask(context.Context, uuid.UUID, string, time.Time) (int64, error)
	FlagShiftEnd(context.Context, uuid.UUID) (int64, error)
	RecordTask(context.Context, uuid.UUID, uuid.UUID, string, string, string, int64, *uuid.UUID, time.Time) error
	MarkProcessed(context.Context, string, uuid.UUID) (bool, error)
	Queue(context.Context, uuid.UUID, time.Time, []uuid.UUID) ([]model.QueuedTask, error)
	Candidate(context.Context, uuid.UUID, uuid.UUID, int, time.Time) (*model.Shift, error)
	Offer(context.Context, model.QueuedTask, model.Shift, time.Time, time.Time) (uuid.UUID, error)
	NotifyShiftEnd(context.Context, model.Assignment, time.Time) error
	ActiveBuildings(context.Context) ([]uuid.UUID, error)
	Notifications(context.Context, uuid.UUID, bool, int, int) (model.Inbox, error)
	ReadNotification(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error)
}

type Outbox interface {
	Save(context.Context, string, model.Event) error
}
type BuildingHours interface {
	GetBuildingHours(context.Context, uuid.UUID) (model.BuildingHours, error)
}
type Transactions interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
