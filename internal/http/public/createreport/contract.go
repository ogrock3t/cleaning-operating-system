package createreport

import (
	"context"

	"github.com/google/uuid"

	reportcreate "github.com/ogrock3t/cleaning-operating-system/internal/usecase/report/create"
)

type CreateReport interface {
	Execute(context.Context, string, uuid.UUID, *string, string) (reportcreate.Output, error)
}
