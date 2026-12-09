package admin

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/admin"
	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Repository struct {
	tx        *transaction.Manager
	publicURL string
}

func New(tx *transaction.Manager, publicURL string) *Repository { return &Repository{tx, publicURL} }
func dbError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return rules.ErrNotFound
	}
	var p *pgconn.PgError
	if errors.As(err, &p) {
		switch p.Code {
		case "23505":
			return rules.Conflict("Запись с таким логином или помещением уже существует.")
		case "23P01":
			return rules.Conflict("Смена пересекается с другой сменой сотрудника.")
		case "23503":
			return rules.Conflict("Связанная запись не найдена или уже используется.")
		case "23514":
			return rules.Conflict("Проверьте значения полей и рабочие интервалы.")
		}
	}
	return err
}
func changed(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return dbError(err)
	}
	if tag.RowsAffected() == 0 {
		return rules.ErrNotFound
	}
	return nil
}
func page[T any](ctx context.Context, db transaction.Executor, sql string, f model.AdminFilter, args ...any) (model.Page[T], error) {
	var raw []byte
	err := db.QueryRow(ctx, sql, args...).Scan(&raw)
	if err != nil {
		return model.Page[T]{}, dbError(err)
	}
	items := []T{}
	if err = json.Unmarshal(raw, &items); err != nil {
		return model.Page[T]{}, err
	}
	result := model.Page[T]{Items: items}
	if len(items) > f.Limit {
		next := f.Offset + f.Limit
		result.Items = items[:f.Limit]
		result.NextOffset = &next
	}
	return result, nil
}
func (r *Repository) Buildings(ctx context.Context, f model.AdminFilter) (model.Page[model.AdminBuilding], error) {
	return page[model.AdminBuilding](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.name,x.id),'[]') FROM (
 SELECT b.id,b.name,b.time_zone,(SELECT jsonb_agg(jsonb_build_object('weekday',weekday,
 'opens_at',lpad((opens_minute/60)::text,2,'0')||':'||lpad((opens_minute%60)::text,2,'0'),
 'closes_at',lpad((closes_minute/60)::text,2,'0')||':'||lpad((closes_minute%60)::text,2,'0')) ORDER BY weekday,opens_minute)
 FROM building_hours WHERE building_id=b.id) AS weekly_hours FROM buildings b WHERE ($1::uuid IS NULL OR b.id=$1)
 ORDER BY b.name,b.id LIMIT $2 OFFSET $3) x`, f, f.BuildingID, f.Limit+1, f.Offset)
}
func (r *Repository) Locations(ctx context.Context, f model.AdminFilter) (model.Page[model.AdminLocation], error) {
	return page[model.AdminLocation](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.floor,x.room,x.id) FILTER(WHERE x.id IS NOT NULL),'[]') FROM (
 SELECT l.id,l.floor,l.room,jsonb_build_object('id',l.id,'building_id',b.id,'building_name',b.name,'floor',l.floor,'room',l.room) AS address,
 $4::text||'/q/'||q.token AS qr_url FROM locations l JOIN buildings b ON b.id=l.building_id
 JOIN qr_codes q ON q.location_id=l.id AND q.revoked_at IS NULL WHERE ($1::uuid IS NULL OR l.building_id=$1)
 ORDER BY l.floor,l.room,l.id LIMIT $2 OFFSET $3) x`, f, f.BuildingID, f.Limit+1, f.Offset, r.publicURL)
}
func (r *Repository) Users(ctx context.Context, f model.AdminFilter) (model.Page[model.StaffUser], error) {
	return page[model.StaffUser](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.name,x.id),'[]') FROM (
 SELECT id,login,name,role,building_id,active FROM users WHERE ($1::uuid IS NULL OR building_id=$1) AND ($4='' OR role=$4)
 ORDER BY name,id LIMIT $2 OFFSET $3) x`, f, f.BuildingID, f.Limit+1, f.Offset, f.Role)
}
func (r *Repository) Shifts(ctx context.Context, f model.AdminFilter) (model.Page[model.Shift], error) {
	return page[model.Shift](ctx, r.tx.Executor(ctx), `SELECT coalesce(jsonb_agg(x ORDER BY x.starts_at DESC,x.id),'[]') FROM (
 SELECT id,user_id,building_id,starts_at,ends_at,started_at,ended_at,status FROM shifts
 WHERE ($1::uuid IS NULL OR building_id=$1) AND ($4::uuid IS NULL OR user_id=$4)
 AND ($5::timestamptz IS NULL OR ends_at>$5) AND ($6::timestamptz IS NULL OR starts_at<$6)
 ORDER BY starts_at DESC,id LIMIT $2 OFFSET $3) x`, f, f.BuildingID, f.Limit+1, f.Offset, f.UserID, f.From, f.To)
}
func (r *Repository) LocationBuilding(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	var b uuid.UUID
	err := r.tx.Executor(ctx).QueryRow(ctx, "SELECT building_id FROM locations WHERE id=$1", id).Scan(&b)
	return b, dbError(err)
}
func (r *Repository) QRToken(ctx context.Context, id uuid.UUID) (string, error) {
	var s string
	err := r.tx.Executor(ctx).QueryRow(ctx, "SELECT token FROM qr_codes WHERE location_id=$1 AND revoked_at IS NULL", id).Scan(&s)
	return s, dbError(err)
}
func (r *Repository) User(ctx context.Context, id uuid.UUID) (model.StaffUser, error) {
	var u model.StaffUser
	err := r.tx.Executor(ctx).QueryRow(ctx, "SELECT id,login,name,role,building_id,active FROM users WHERE id=$1 FOR UPDATE", id).Scan(&u.ID, &u.Login, &u.Name, &u.Role, &u.BuildingID, &u.Active)
	return u, dbError(err)
}
func (r *Repository) Shift(ctx context.Context, id uuid.UUID) (model.Shift, error) {
	var s model.Shift
	err := r.tx.Executor(ctx).QueryRow(ctx, "SELECT id,user_id,building_id,starts_at,ends_at,started_at,ended_at,status FROM shifts WHERE id=$1 FOR UPDATE", id).Scan(&s.ID, &s.UserID, &s.BuildingID, &s.StartsAt, &s.EndsAt, &s.StartedAt, &s.EndedAt, &s.Status)
	return s, dbError(err)
}
func changedExec(ctx context.Context, db transaction.Executor, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	return changed(tag, err)
}

func (r *Repository) Location(ctx context.Context, id uuid.UUID) (model.AdminLocation, error) {
	var room model.AdminLocation
	var token string
	err := r.tx.Executor(ctx).QueryRow(ctx, `SELECT l.id,b.id,b.name,l.floor,l.room,q.token
 FROM locations l JOIN buildings b ON b.id=l.building_id JOIN qr_codes q ON q.location_id=l.id AND q.revoked_at IS NULL
 WHERE l.id=$1`, id).Scan(&room.Address.ID, &room.Address.BuildingID, &room.Address.BuildingName, &room.Address.Floor, &room.Address.Room, &token)
	room.QRURL = r.publicURL + "/q/" + token
	return room, dbError(err)
}
