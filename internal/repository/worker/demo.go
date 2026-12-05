package worker

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (r *Repository) CreateDemoShift(ctx context.Context, userID, buildingID uuid.UUID, at, until time.Time) (*model.Shift, error) {
	db := r.tx.Executor(ctx)
	// Older demo shifts may still occupy the rest of their original scheduled window.
	_, err := db.Exec(ctx, `
		UPDATE shifts SET ends_at=greatest(ended_at, starts_at + interval '1 microsecond')
		WHERE user_id=$1 AND building_id=$2 AND status='ENDED' AND ended_at<=$3 AND ends_at>$3`, userID, buildingID, at)
	if err != nil {
		return nil, err
	}
	return scanShift(db.QueryRow(ctx, `
		INSERT INTO shifts(user_id,building_id,starts_at,ends_at,started_at,status,available)
		VALUES ($1,$2,$3,$4,$3,'ACTIVE',true) RETURNING `+shiftFields, userID, buildingID, at, until))
}

func (r *Repository) DemoQueue(ctx context.Context, buildingID uuid.UUID, roomIDs []uuid.UUID) ([]model.WorkerTask, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT t.number, l.room, t.problem_type
		FROM tasks t JOIN locations l ON l.id=t.location_id
		WHERE t.building_id=$1 AND t.location_id=ANY($2::uuid[]) AND t.status='CREATED'
		ORDER BY t.created_at,t.id`, buildingID, roomIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.WorkerTask, error) {
		var item model.WorkerTask
		err := row.Scan(&item.Number, &item.Room, &item.Problem)
		return item, err
	})
}

func (r *Repository) ExpiredDemoOffers(ctx context.Context, workerID uuid.UUID, roomIDs []uuid.UUID, at time.Time) ([]model.Assignment, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, assignmentQuery+`
		WHERE a.worker_id=$1 AND t.location_id=ANY($2::uuid[]) AND a.respond_by<=$3
		AND a.closed_at IS NULL AND t.status='ASSIGNED' FOR UPDATE OF a,t`, workerID, roomIDs, at)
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

func (r *Repository) RequeueDemoTask(ctx context.Context, id uuid.UUID) (int64, int, error) {
	var version int64
	var cycle int
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		UPDATE tasks SET status='CREATED',version=version+1,cycle=cycle+1,attention_reasons='{}'
		WHERE id=$1 RETURNING version,cycle`, id).Scan(&version, &cycle)
	return version, cycle, err
}
