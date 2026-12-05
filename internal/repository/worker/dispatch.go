package worker

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (r *Repository) MarkProcessed(ctx context.Context, consumer string, id uuid.UUID) (bool, error) {
	tag, err := r.tx.Executor(ctx).Exec(ctx, `
		INSERT INTO processed_events(consumer_name,event_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, consumer, id)
	return tag.RowsAffected() == 1, err
}

func (r *Repository) Queue(ctx context.Context, buildingID uuid.UUID, at time.Time, practiceRooms []uuid.UUID) ([]model.QueuedTask, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT id, cycle FROM tasks WHERE building_id=$1 AND status='CREATED' AND (retry_from IS NULL OR retry_from <= $2)
		ORDER BY CASE WHEN location_id=ANY($3::uuid[]) THEN 5
			WHEN priority='CRITICAL' THEN 1 WHEN priority='HIGH' THEN 2 WHEN priority='MEDIUM' THEN 3 ELSE 4 END,
			created_at, id
		FOR UPDATE`, buildingID, at, practiceRooms)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.QueuedTask, error) {
		var item model.QueuedTask
		err := row.Scan(&item.ID, &item.Cycle)
		return item, err
	})
}

func (r *Repository) Candidate(ctx context.Context, buildingID, taskID uuid.UUID, cycle int, at time.Time) (*model.Shift, error) {
	return scanShift(r.tx.Executor(ctx).QueryRow(ctx, `
		SELECT s.id, s.user_id, s.building_id, s.starts_at, s.ends_at, s.started_at, s.ended_at, s.status, s.available
		FROM shifts s JOIN users u ON u.id=s.user_id
		WHERE s.building_id=$1 AND u.building_id=$1 AND u.active AND u.role='WORKER'
			AND s.status='ACTIVE' AND s.available AND s.starts_at <= $4 AND s.ends_at > $4
			AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.worker_id=u.id AND a.closed_at IS NULL)
			AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.worker_id=u.id AND a.task_id=$2 AND a.cycle=$3)
		ORDER BY (SELECT count(*) FROM assignments a WHERE a.shift_id=s.id), u.id LIMIT 1`, buildingID, taskID, cycle, at))
}

func (r *Repository) Offer(ctx context.Context, pending model.QueuedTask, shift model.Shift, at, deadline time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		INSERT INTO assignments(task_id, building_id, worker_id, shift_id, mode, cycle, assigned_at, respond_by)
		VALUES($1,$2,$3,$4,'AUTO',$5,$6,$7) RETURNING id`,
		pending.ID, shift.BuildingID, shift.UserID, shift.ID, pending.Cycle, at, deadline).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	_, err = r.tx.Executor(ctx).Exec(ctx, `
		INSERT INTO notifications(recipient_id, task_id, assignment_id, type, dedupe_key, created_at)
		VALUES($1,$2,$3,'ASSIGNMENT_OFFERED',$4,$5)`, shift.UserID, pending.ID, id, id.String(), at)
	return id, err
}

func (r *Repository) NotifyShiftEnd(ctx context.Context, assignment model.Assignment, at time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, `
		INSERT INTO notifications(recipient_id,task_id,assignment_id,type,dedupe_key,created_at)
		SELECT id,$1,$2,'SHIFT_ENDED_WITH_TASK',$3,$4 FROM users WHERE role='ADMIN' AND active
		ON CONFLICT (recipient_id,type,dedupe_key) DO NOTHING`, assignment.TaskID, assignment.ID, assignment.ID.String(), at)
	return err
}

func (r *Repository) ActiveBuildings(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, "SELECT DISTINCT building_id FROM shifts WHERE status='ACTIVE'")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
