package openform

import (
	"context"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type OpenQR interface {
	Execute(context.Context, string) (model.QRLocation, error)
}
