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

func (r *Repository) Queue(ctx context.Context, buildingID uuid.UUID, practiceRooms []uuid.UUID) ([]model.QueuedTask, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT t.id,t.cycle,t.retry_from,
			(SELECT a.id FROM assignments a WHERE a.task_id=t.id ORDER BY a.assigned_at DESC,a.id DESC LIMIT 1),
			EXISTS (SELECT 1 FROM assignments a WHERE a.task_id=t.id AND a.cycle=t.cycle AND a.close_reason IN ('DECLINED','TIMEOUT'))
		FROM tasks t WHERE t.building_id=$1 AND t.status='CREATED'
		ORDER BY CASE WHEN t.location_id=ANY($2::uuid[]) THEN 5
			WHEN t.priority='CRITICAL' THEN 1 WHEN t.priority='HIGH' THEN 2 WHEN t.priority='MEDIUM' THEN 3 ELSE 4 END,
			t.created_at,t.id
		FOR UPDATE OF t`, buildingID, practiceRooms)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.QueuedTask, error) {
		var item model.QueuedTask
		err := row.Scan(&item.ID, &item.Cycle, &item.RetryFrom, &item.PriorAssignmentID, &item.HasFailedOffer)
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
			AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.worker_id=u.id AND a.task_id=$2 AND a.cycle=$3 AND a.close_reason IN ('DECLINED','TIMEOUT'))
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

func (r *Repository) NotifyAdmins(ctx context.Context, taskID uuid.UUID, assignmentID *uuid.UUID, kind, key string, at time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, `
		INSERT INTO notifications(recipient_id,task_id,assignment_id,type,dedupe_key,created_at)
		SELECT id,$1,$2,$3,$4,$5 FROM users WHERE role='ADMIN' AND active
		AND (building_id IS NULL OR building_id=(SELECT building_id FROM tasks WHERE id=$1))
		ON CONFLICT DO NOTHING`, taskID, assignmentID, kind, key, at)
	return err
}

func (r *Repository) PendingBuildings(ctx context.Context, at time.Time) ([]uuid.UUID, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT building_id FROM shifts WHERE status='ACTIVE'
		UNION
		SELECT building_id FROM tasks
		WHERE status<>'CANCELLED' AND overdue_at IS NULL AND reaction_deadline<$1
			AND (coalesce(first_started_at,completed_at) IS NULL OR coalesce(first_started_at,completed_at)>reaction_deadline)
		ORDER BY building_id`, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (r *Repository) AssignTask(ctx context.Context, id uuid.UUID, cycle int) (int64, error) {
	var version int64
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		UPDATE tasks SET status='ASSIGNED',version=version+1,
			retry_from=CASE WHEN cycle<>$2 THEN NULL ELSE retry_from END,
			cycle=$2,attention_reasons=array_remove(attention_reasons,'CANDIDATES_EXHAUSTED')
		WHERE id=$1 RETURNING version`, id, cycle).Scan(&version)
	return version, err
}

func (r *Repository) FlagExhaustion(ctx context.Context, id uuid.UUID, retryFrom time.Time) (int64, error) {
	var version int64
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		UPDATE tasks SET retry_from=$2,version=version+1,
			attention_reasons=array_append(attention_reasons,'CANDIDATES_EXHAUSTED')
		WHERE id=$1 RETURNING version`, id, retryFrom).Scan(&version)
	return version, err
}

func (r *Repository) ExpiredOffers(ctx context.Context, buildingID uuid.UUID, at time.Time) ([]model.Assignment, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, assignmentQuery+`
		WHERE a.building_id=$1 AND a.respond_by<=$2 AND a.closed_at IS NULL AND t.status='ASSIGNED'
		ORDER BY a.respond_by,a.id FOR UPDATE OF a,t`, buildingID, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.Assignment, error) {
		item, err := scanAssignment(row)
		if err != nil {
			return model.Assignment{}, err
		}
		return *item, nil
	})
}

func (r *Repository) FlagOverdue(ctx context.Context, buildingID uuid.UUID, at time.Time) ([]model.OverdueTask, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		UPDATE tasks SET overdue_at=reaction_deadline,version=version+1
		WHERE building_id=$1 AND overdue_at IS NULL AND status<>'CANCELLED'
			AND reaction_deadline<$2 AND (coalesce(first_started_at,completed_at) IS NULL OR coalesce(first_started_at,completed_at)>reaction_deadline)
		RETURNING id,status,version,reaction_deadline`, buildingID, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.OverdueTask, error) {
		var item model.OverdueTask
		err := row.Scan(&item.ID, &item.Status, &item.Version, &item.Deadline)
		return item, err
	})
}
