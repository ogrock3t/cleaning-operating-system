package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/repository/sqlc"
)

type Repository struct {
	transactions *transaction.Manager
}

func New(transactions *transaction.Manager) *Repository {
	return &Repository{transactions: transactions}
}

func (r *Repository) EnsureAdministrator(ctx context.Context, login, passwordHash string) error {
	queries := sqlc.New(r.transactions.Executor(ctx))
	if err := queries.EnsureAdministrator(ctx, sqlc.EnsureAdministratorParams{
		Login: login, PasswordHash: passwordHash,
	}); err != nil {
		return fmt.Errorf("create initial administrator: %w", err)
	}

	account, err := queries.GetBootstrapAccount(ctx, login)
	if err != nil {
		return fmt.Errorf("check initial administrator: %w", err)
	}
	if account.Role != "ADMIN" || !account.Active {
		return fmt.Errorf("configured initial administrator login belongs to an inactive or non-admin account")
	}
	return nil
}

func (r *Repository) EnsureDemo(ctx context.Context, passwordHash string, startsAt, endsAt time.Time) error {
	queries := sqlc.New(r.transactions.Executor(ctx))
	buildings := []struct {
		index      byte
		name, room string
	}{
		{1, "Демо-корпус А", "А-101"},
		{2, "Демо-корпус Б", "Б-101"},
	}
	for _, building := range buildings {
		if err := ensureDemoBuilding(ctx, queries, building.index, building.name, building.room); err != nil {
			return err
		}
	}

	workers := []struct {
		index, building byte
		login, name     string
	}{
		{1, 1, "demo-worker-a", "Сотрудник корпуса А"},
		{2, 1, "demo-worker-a2", "Второй сотрудник корпуса А"},
		{3, 2, "demo-worker-b", "Сотрудник корпуса Б"},
	}
	for _, worker := range workers {
		userID := demoID(3, worker.index)
		buildingID := demoID(1, worker.building)
		if err := queries.EnsureDemoWorker(ctx, sqlc.EnsureDemoWorkerParams{
			ID: userID, Login: worker.login, Name: worker.name, BuildingID: buildingID, PasswordHash: passwordHash,
		}); err != nil {
			return fmt.Errorf("create demo worker: %w", err)
		}
		if err := queries.EnsureDemoShift(ctx, sqlc.EnsureDemoShiftParams{
			UserID: userID, BuildingID: buildingID,
			StartsAt: pgtype.Timestamptz{Time: startsAt, Valid: true},
			EndsAt:   pgtype.Timestamptz{Time: endsAt, Valid: true},
		}); err != nil {
			return fmt.Errorf("plan demo shift: %w", err)
		}
	}
	return nil
}

func ensureDemoBuilding(ctx context.Context, queries *sqlc.Queries, index byte, name, room string) error {
	buildingID := demoID(1, index)
	if err := queries.EnsureDemoBuilding(ctx, sqlc.EnsureDemoBuildingParams{ID: buildingID, Name: name}); err != nil {
		return fmt.Errorf("create demo building: %w", err)
	}
	if err := queries.EnsureDemoHours(ctx, buildingID); err != nil {
		return fmt.Errorf("create demo building hours: %w", err)
	}

	locationID := demoID(2, index)
	if err := queries.EnsureDemoLocation(ctx, sqlc.EnsureDemoLocationParams{
		ID: locationID, BuildingID: buildingID, Room: room,
	}); err != nil {
		return fmt.Errorf("create demo location: %w", err)
	}

	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return fmt.Errorf("generate demo QR token: %w", err)
	}
	if err := queries.EnsureDemoQR(ctx, sqlc.EnsureDemoQRParams{
		LocationID: locationID, Token: base64.RawURLEncoding.EncodeToString(token[:]),
	}); err != nil {
		return fmt.Errorf("create demo QR: %w", err)
	}
	return nil
}

func demoID(kind, index byte) pgtype.UUID {
	return pgtype.UUID{
		Bytes: [16]byte{0: 0xc1, 6: 0x40, 8: 0x80, 14: kind, 15: index},
		Valid: true,
	}
}
