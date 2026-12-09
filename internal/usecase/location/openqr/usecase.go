package openqr

import (
	"context"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/location"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Usecase struct {
	locations Locations
}

func New(locations Locations) *Usecase {
	return &Usecase{locations: locations}
}

func (u *Usecase) Execute(ctx context.Context, token string) (model.QRLocation, error) {
	if !location.ValidQR(token) {
		return model.QRLocation{}, location.ErrQRNotFound
	}
	return u.locations.FindCurrentQR(ctx, token)
}
