package create

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/report"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Locations interface {
	LockCurrentQR(context.Context, string) (model.QRLocation, error)
	GetBuildingHours(context.Context, uuid.UUID) (model.BuildingHours, error)
}

type Reports interface {
	FindByKey(context.Context, uuid.UUID, uuid.UUID) (model.StoredReport, bool, error)
	Save(context.Context, model.NewReport) (model.ReportReceipt, error)
}

type Tasks interface {
	FindActiveForUpdate(context.Context, uuid.UUID, report.ProblemType) (model.TaskRef, bool, error)
	Create(context.Context, model.NewTask) (model.TaskRef, error)
	RecordReport(context.Context, model.TaskRef, uuid.UUID, time.Time, bool) error
}

type Outbox interface {
	Save(context.Context, string, model.Event) error
}

type Transactions interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
