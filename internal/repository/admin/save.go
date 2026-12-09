package admin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"github.com/google/uuid"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"time"
)

func (r *Repository) LockCatalog(ctx context.Context) error {
	if _, err := r.tx.Executor(ctx).Exec(ctx, "SELECT pg_advisory_xact_lock(684215)"); err != nil {
		return err
	}
	// Same building locks as worker commands protect role, availability and shift changes.
	_, err := r.tx.Executor(ctx).Exec(ctx, "SELECT id FROM buildings ORDER BY id FOR UPDATE")
	return err
}
func (r *Repository) SaveBuilding(ctx context.Context, id uuid.UUID, in model.BuildingInput) error {
	db := r.tx.Executor(ctx)
	if id == uuid.Nil {
		id = uuid.New()
		if _, err := db.Exec(ctx, "INSERT INTO buildings(id,name,time_zone)VALUES($1,$2,$3)", id, in.Name, in.TimeZone); err != nil {
			return dbError(err)
		}
	} else {
		if err := changedExec(ctx, db, "UPDATE buildings SET name=$2,time_zone=$3 WHERE id=$1", id, in.Name, in.TimeZone); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "DELETE FROM building_hours WHERE building_id=$1", id); err != nil {
			return err
		}
	}
	for _, h := range in.Hours {
		opens, _ := rules.Minute(h.Opens, false)
		closes, _ := rules.Minute(h.Closes, true)
		if _, err := db.Exec(ctx, "INSERT INTO building_hours VALUES($1,$2,$3,$4)", id, h.Weekday, opens, closes); err != nil {
			return dbError(err)
		}
	}
	return nil
}
func (r *Repository) SaveLocation(ctx context.Context, id uuid.UUID, in model.LocationInput) error {
	if id == uuid.Nil {
		id = uuid.New()
		if _, err := r.tx.Executor(ctx).Exec(ctx, "INSERT INTO locations(id,building_id,floor,room)VALUES($1,$2,$3,$4)", id, in.BuildingID, in.Floor, in.Room); err != nil {
			return dbError(err)
		}
		return r.RotateQR(ctx, id, time.Now())
	}
	return changedExec(ctx, r.tx.Executor(ctx), "UPDATE locations SET floor=$2,room=$3 WHERE id=$1", id, in.Floor, in.Room)
}
func (r *Repository) RotateQR(ctx context.Context, id uuid.UUID, now time.Time) error {
	db := r.tx.Executor(ctx)
	var location uuid.UUID
	if err := db.QueryRow(ctx, "SELECT id FROM locations WHERE id=$1 FOR UPDATE", id).Scan(&location); err != nil {
		return dbError(err)
	}
	// Registration also locks the current QR, so rotation and submission remain atomic.
	if _, err := db.Exec(ctx, "UPDATE qr_codes SET revoked_at=$2 WHERE location_id=$1 AND revoked_at IS NULL", id, now); err != nil {
		return err
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "INSERT INTO qr_codes(location_id,token,created_at)VALUES($1,$2,$3)", id, base64.RawURLEncoding.EncodeToString(raw[:]), now)
	return dbError(err)
}
func (r *Repository) SaveUser(ctx context.Context, id uuid.UUID, in model.UserInput, hash string, at time.Time) error {
	db := r.tx.Executor(ctx)
	if id == uuid.Nil {
		_, err := db.Exec(ctx, "INSERT INTO users(login,name,role,building_id,password_hash,active)VALUES($1,$2,$3,$4,$5,$6)", in.Login, in.Name, in.Role, in.BuildingID, hash, in.Active)
		return dbError(err)
	}
	before, err := r.User(ctx, id)
	if err != nil {
		return err
	}
	sameBuilding := before.BuildingID == nil && in.BuildingID == nil || before.BuildingID != nil && in.BuildingID != nil && *before.BuildingID == *in.BuildingID
	securityChange := before.Role != in.Role || !sameBuilding || before.Active != in.Active
	if securityChange {
		var busy bool
		err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM assignments WHERE worker_id=$1 AND closed_at IS NULL)
   OR EXISTS(SELECT 1 FROM shifts WHERE user_id=$1 AND status IN ('ACTIVE','PLANNED') AND ends_at>$2)`, id, at).Scan(&busy)
		if err != nil {
			return err
		}
		if busy {
			return rules.Conflict("Сначала переназначьте текущую задачу, завершите активную смену и отмените будущие смены сотрудника.")
		}
		if before.Role == "ADMIN" && before.BuildingID == nil && before.Active && (!in.Active || in.Role != "ADMIN" || in.BuildingID != nil) {
			var count int
			if err := db.QueryRow(ctx, "SELECT count(*) FROM users WHERE role='ADMIN' AND building_id IS NULL AND active").Scan(&count); err != nil {
				return err
			}
			if count <= 1 {
				return rules.Conflict("Должен остаться хотя бы один активный общий администратор.")
			}
		}
		if _, err := db.Exec(ctx, "UPDATE sessions SET revoked_at=$2 WHERE user_id=$1 AND revoked_at IS NULL", id, at); err != nil {
			return err
		}
	}
	return changedExec(ctx, db, "UPDATE users SET name=$2,role=$3,building_id=$4,active=$5 WHERE id=$1", id, in.Name, in.Role, in.BuildingID, in.Active)
}
func (r *Repository) SetPassword(ctx context.Context, id uuid.UUID, hash string, at time.Time) error {
	db := r.tx.Executor(ctx)
	if err := changedExec(ctx, db, "UPDATE users SET password_hash=$2 WHERE id=$1", id, hash); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "UPDATE sessions SET revoked_at=$2 WHERE user_id=$1 AND revoked_at IS NULL", id, at)
	return err
}
func (r *Repository) SaveShift(ctx context.Context, id uuid.UUID, in model.ShiftInput) error {
	db := r.tx.Executor(ctx)
	if id == uuid.Nil {
		return changedExec(ctx, db, `INSERT INTO shifts(user_id,building_id,starts_at,ends_at)
 SELECT id,building_id,$2,$3 FROM users WHERE id=$1 AND active AND role='WORKER'`, in.UserID, in.StartsAt, in.EndsAt)
	}
	return changedExec(ctx, db, "UPDATE shifts SET starts_at=$2,ends_at=$3 WHERE id=$1 AND status='PLANNED'", id, in.StartsAt, in.EndsAt)
}
func (r *Repository) CancelShift(ctx context.Context, id uuid.UUID) error {
	return changedExec(ctx, r.tx.Executor(ctx), "UPDATE shifts SET status='CANCELLED' WHERE id=$1 AND status='PLANNED'", id)
}
