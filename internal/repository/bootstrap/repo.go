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

func (r *Repository) EnsureDemo(ctx context.Context, passwordHash, adminPasswordHash string, cleanerOnly bool, startsAt, endsAt time.Time) error {
	queries := sqlc.New(r.transactions.Executor(ctx))
	buildings := []struct {
		index      byte
		name, room string
	}{
		{1, demo.Campuses()[0].Name, "А-101"},
		{2, demo.Campuses()[1].Name, "Б-101"},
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
	return r.ensureCampuses(ctx, queries, passwordHash, adminPasswordHash)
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
			SELECT t.id FROM tasks t WHERE t.location_id=q.location_id
			ORDER BY t.number DESC LIMIT 1
		), q.location_id)
		FROM qr_codes q WHERE q.location_id=$1 AND q.revoked_at IS NULL
		AND NOT EXISTS (
			SELECT 1 FROM tasks t WHERE t.location_id=q.location_id
			AND t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS')
		)`, room.ID).Scan(&token, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", uuid.Nil, nil
	}
	return token, key, err
}

func postgresID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func (r *Repository) ensureCampuses(ctx context.Context, queries *sqlc.Queries, cleanerHash, adminHash string) error {
	db := r.transactions.Executor(ctx)
	for _, campus := range demo.Campuses() {
		buildingID := demo.ID(1, campus.Index)
		for _, room := range campus.Restrooms {
			locationID := demo.ID(2, room.Index)
			if err := queries.EnsureDemoLocation(ctx, sqlc.EnsureDemoLocationParams{ID: postgresID(locationID), BuildingID: postgresID(buildingID), Room: room.Name}); err != nil {
				return fmt.Errorf("create campus restroom: %w", err)
			}
			// A rotated published token must stay revoked across demo restarts.
			var published bool
			if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM qr_codes WHERE location_id=$1)", locationID).Scan(&published); err != nil {
				return err
			}
			if published {
				continue
			}
			if err := queries.EnsureDemoQR(ctx, sqlc.EnsureDemoQRParams{LocationID: postgresID(locationID), Token: room.Token}); err != nil {
				return fmt.Errorf("create campus QR: %w", err)
			}
		}
		for _, cleaner := range campus.Cleaners {
			_, err := db.Exec(ctx, `INSERT INTO users(id,login,name,role,building_id,password_hash)
    VALUES($1,$2,$3,'WORKER',$4,$5) ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name WHERE users.name IN ('Сотрудник корпуса А','Сотрудник корпуса Б')`, demo.ID(3, cleaner.Index), cleaner.Login, cleaner.Name, buildingID, cleanerHash)
			if err != nil {
				return fmt.Errorf("create campus cleaner: %w", err)
			}
		}
		_, err := db.Exec(ctx, `INSERT INTO users(id,login,name,role,building_id,password_hash)
   VALUES($1,$2,$3,'ADMIN',$4,$5) ON CONFLICT(id) DO NOTHING`, demo.ID(4, campus.Index), campus.AdminLogin, "Администратор · "+campus.Name, buildingID, adminHash)
		if err != nil {
			return fmt.Errorf("create campus administrator: %w", err)
		}
	}
	return nil
}
