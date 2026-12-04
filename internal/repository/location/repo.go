package location

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/building"
	domainlocation "github.com/ogrock3t/cleaning-operating-system/internal/domain/location"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

type Repository struct {
	tx *transaction.Manager
}

func New(tx *transaction.Manager) *Repository {
	return &Repository{tx: tx}
}

func (r *Repository) FindCurrentQR(ctx context.Context, token string) (model.QRLocation, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).FindCurrentQR(ctx, token)
	return qrLocation(row.QrCode, row.Location, row.BuildingName, err)
}

func (r *Repository) LockCurrentQR(ctx context.Context, token string) (model.QRLocation, error) {
	row, err := sqlc.New(r.tx.Executor(ctx)).LockCurrentQR(ctx, token)
	return qrLocation(row.QrCode, row.Location, row.BuildingName, err)
}

func qrLocation(code sqlc.QrCode, room sqlc.Location, buildingName string, err error) (model.QRLocation, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return model.QRLocation{}, domainlocation.ErrQRNotFound
	}
	if err != nil {
		return model.QRLocation{}, fmt.Errorf("load QR location: %w", err)
	}
	return model.QRLocation{
		QRCodeID: uuid.UUID(code.ID.Bytes), ID: uuid.UUID(room.ID.Bytes),
		BuildingID: uuid.UUID(room.BuildingID.Bytes), BuildingName: buildingName,
		Floor: room.Floor, Room: room.Room,
	}, nil
}

func (r *Repository) GetBuildingHours(ctx context.Context, id uuid.UUID) (model.BuildingHours, error) {
	rows, err := sqlc.New(r.tx.Executor(ctx)).GetPublicBuildingHours(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return model.BuildingHours{}, fmt.Errorf("load building hours: %w", err)
	}
	if len(rows) == 0 {
		return model.BuildingHours{}, fmt.Errorf("building has no opening hours")
	}
	result := model.BuildingHours{TimeZone: rows[0].TimeZone, Hours: make([]building.Hours, 0, len(rows))}
	for _, row := range rows {
		result.Hours = append(result.Hours, building.Hours{
			Weekday: int(row.Weekday), Opens: int(row.OpensMinute), Closes: int(row.ClosesMinute),
		})
	}
	return result, nil
}
