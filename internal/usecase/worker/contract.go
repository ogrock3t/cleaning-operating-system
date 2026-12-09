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
	RequeueDemoTask(context.Context, uuid.UUID) (version int64, cycle int, err error)
	EndShift(context.Context, uuid.UUID, time.Time) error
	SetAvailable(context.Context, uuid.UUID, bool) error
	BumpAvailabilityVersion(context.Context, uuid.UUID) (int64, error)
	ExpiredShifts(context.Context, uuid.UUID, time.Time) ([]model.Shift, error)
	CurrentAssignment(context.Context, uuid.UUID) (*model.Assignment, error)
	AvailableTasksForWorker(context.Context, uuid.UUID, uuid.UUID) ([]model.AvailableTask, error)
	LockTaskForClaim(context.Context, uuid.UUID, uuid.UUID) (*model.QueuedTask, error)
	LockAssignment(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*model.Assignment, error)
	AcceptAssignment(context.Context, uuid.UUID, time.Time) error
	CloseAssignment(context.Context, uuid.UUID, string, time.Time) error
	UpdateTask(context.Context, uuid.UUID, string, time.Time) (int64, error)
	FlagAssignmentAttention(context.Context, uuid.UUID, string) (int64, error)
	RecordTask(context.Context, model.TaskChange) error
	ExpiredOffers(context.Context, uuid.UUID, time.Time) ([]model.Assignment, error)
	FlagExhaustion(context.Context, uuid.UUID, time.Time) (int64, error)
	FlagOverdue(context.Context, uuid.UUID, time.Time) ([]model.OverdueTask, error)
	AssignTask(context.Context, uuid.UUID, int) (int64, error)
	MarkProcessed(context.Context, string, uuid.UUID) (bool, error)
	Queue(context.Context, uuid.UUID, []uuid.UUID) ([]model.QueuedTask, error)
	Candidate(context.Context, uuid.UUID, uuid.UUID, int, time.Time) (*model.Shift, error)
	Offer(context.Context, model.QueuedTask, model.Shift, time.Time, time.Time) (uuid.UUID, error)
	NotifyAdmins(context.Context, uuid.UUID, *uuid.UUID, string, string, time.Time) error
	PendingBuildings(context.Context, time.Time) ([]uuid.UUID, error)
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
