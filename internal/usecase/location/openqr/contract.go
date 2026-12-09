package openqr

import (
	"context"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Locations interface {
	FindCurrentQR(context.Context, string) (model.QRLocation, error)
}
