package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
	"github.com/ogrock3t/cleaning-operating-system/internal/domain/demo"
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

func (r *Repository) EnsureDemo(ctx context.Context, passwordHash string, cleanerOnly bool, startsAt, endsAt time.Time) error {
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

	type demoWorker struct {
		index, building byte
		login, name     string
	}
	workers := []demoWorker{
		{1, 1, "demo-worker-a", "Сотрудник корпуса А"},
		{2, 1, "demo-worker-a2", "Второй сотрудник корпуса А"},
		{3, 2, "demo-worker-b", "Сотрудник корпуса Б"},
	}
	if cleanerOnly {
		workers = []demoWorker{{4, 1, account.DemoCleanerLogin, "Сотрудник корпуса А"}}
		for _, room := range demo.Rooms() {
			if err := ensureDemoLocation(ctx, queries, postgresID(room.ID), postgresID(demo.BuildingID()), room.Name); err != nil {
				return err
			}
		}
	}
	for _, worker := range workers {
		userID := postgresID(demo.ID(3, worker.index))
		buildingID := postgresID(demo.ID(1, worker.building))
		if err := queries.EnsureDemoWorker(ctx, sqlc.EnsureDemoWorkerParams{
			ID: userID, Login: worker.login, Name: worker.name, BuildingID: buildingID, PasswordHash: passwordHash,
		}); err != nil {
			return fmt.Errorf("create demo worker: %w", err)
		}
		if cleanerOnly {
			continue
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

func (r *Repository) DemoQR(ctx context.Context) (string, error) {
	return sqlc.New(r.transactions.Executor(ctx)).GetDemoQR(ctx, postgresID(demo.ID(2, 1)))
}

func ensureDemoBuilding(ctx context.Context, queries *sqlc.Queries, index byte, name, room string) error {
	buildingID := postgresID(demo.ID(1, index))
	if err := queries.EnsureDemoBuilding(ctx, sqlc.EnsureDemoBuildingParams{ID: buildingID, Name: name}); err != nil {
		return fmt.Errorf("create demo building: %w", err)
	}
	if err := queries.EnsureDemoHours(ctx, buildingID); err != nil {
		return fmt.Errorf("create demo building hours: %w", err)
	}

	return ensureDemoLocation(ctx, queries, postgresID(demo.ID(2, index)), buildingID, room)
}

func ensureDemoLocation(ctx context.Context, queries *sqlc.Queries, locationID, buildingID pgtype.UUID, room string) error {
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

func (r *Repository) DemoTaskSlot(ctx context.Context, room demo.Room) (string, uuid.UUID, error) {
	var token string
	var key uuid.UUID
	err := r.transactions.Executor(ctx).QueryRow(ctx, `
		SELECT q.token, coalesce((
			SELECT t.id FROM tasks t WHERE t.location_id=q.location_id AND t.problem_type=$2
			ORDER BY t.number DESC LIMIT 1
		), q.location_id)
		FROM qr_codes q WHERE q.location_id=$1 AND q.revoked_at IS NULL
		AND NOT EXISTS (
			SELECT 1 FROM tasks t WHERE t.location_id=q.location_id AND t.problem_type=$2
			AND t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS')
		)`, room.ID, room.Problem).Scan(&token, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", uuid.Nil, nil
	}
	return token, key, err
}

func postgresID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}
