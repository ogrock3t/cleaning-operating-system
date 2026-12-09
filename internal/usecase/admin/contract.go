package admin

import (
	"context"
	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"time"
)

type Repository interface {
	Location(context.Context, uuid.UUID) (model.AdminLocation, error)
	ActionEventData(context.Context, uuid.UUID) (map[string]any, error)
	LockCatalog(context.Context) error
	Buildings(context.Context, model.AdminFilter) (model.Page[model.AdminBuilding], error)
	Locations(context.Context, model.AdminFilter) (model.Page[model.AdminLocation], error)
	Users(context.Context, model.AdminFilter) (model.Page[model.StaffUser], error)
	Shifts(context.Context, model.AdminFilter) (model.Page[model.Shift], error)
	SaveBuilding(context.Context, uuid.UUID, model.BuildingInput) error
	LocationBuilding(context.Context, uuid.UUID) (uuid.UUID, error)
	SaveLocation(context.Context, uuid.UUID, model.LocationInput) error
	RotateQR(context.Context, uuid.UUID, time.Time) error
	QRToken(context.Context, uuid.UUID) (string, error)
	User(context.Context, uuid.UUID) (model.StaffUser, error)
	SaveUser(context.Context, uuid.UUID, model.UserInput, string, time.Time) error
	SetPassword(context.Context, uuid.UUID, string, time.Time) error
	SaveShift(context.Context, uuid.UUID, model.ShiftInput) error
	Shift(context.Context, uuid.UUID) (model.Shift, error)
	CancelShift(context.Context, uuid.UUID) error
	Task(context.Context, uuid.UUID) (model.AdminTask, error)
	History(context.Context, uuid.UUID, model.AdminFilter) (model.Page[model.AdminHistory], error)
	Candidates(context.Context, uuid.UUID, model.AdminFilter, time.Time) (model.Page[model.AdminCandidate], error)
	ChangeTask(context.Context, model.StaffUser, model.AdminTask, model.AdminTaskAction, time.Time) (int64, error)
}
type Transactions interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
type Outbox interface {
	Save(context.Context, string, model.Event) error
}
