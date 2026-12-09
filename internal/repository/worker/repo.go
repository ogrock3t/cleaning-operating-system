package worker

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Repository struct{ tx *transaction.Manager }

func New(tx *transaction.Manager) *Repository { return &Repository{tx: tx} }

// Queue processing and worker commands acquire this lock before changing assignments.
func (r *Repository) LockBuilding(ctx context.Context, buildingID uuid.UUID) error {
	return r.tx.Executor(ctx).QueryRow(ctx, "SELECT id FROM buildings WHERE id = $1 FOR UPDATE", buildingID).Scan(&buildingID)
}

const shiftFields = "id, user_id, building_id, starts_at, ends_at, started_at, ended_at, status, available"

func scanShift(row pgx.Row) (*model.Shift, error) {
	var shift model.Shift
	err := row.Scan(&shift.ID, &shift.UserID, &shift.BuildingID, &shift.StartsAt, &shift.EndsAt,
		&shift.StartedAt, &shift.EndedAt, &shift.Status, &shift.Available)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &shift, nil
}

func (r *Repository) CurrentShift(ctx context.Context, userID, buildingID uuid.UUID, now time.Time) (*model.Shift, error) {
	return scanShift(r.tx.Executor(ctx).QueryRow(ctx, `SELECT `+shiftFields+`
		FROM shifts WHERE user_id = $1 AND building_id = $2
		AND status IN ('ACTIVE', 'PLANNED') AND ends_at > $3
		ORDER BY (status = 'ACTIVE') DESC, starts_at, id LIMIT 1`, userID, buildingID, now))
}

func (r *Repository) Shift(ctx context.Context, id, userID, buildingID uuid.UUID) (*model.Shift, error) {
	return scanShift(r.tx.Executor(ctx).QueryRow(ctx, "SELECT "+shiftFields+
		" FROM shifts WHERE id = $1 AND user_id = $2 AND building_id = $3 FOR UPDATE", id, userID, buildingID))
}

func (r *Repository) StartShift(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE shifts SET status='ACTIVE', started_at=$2, available=true WHERE id=$1", id, now)
	return err
}

func (r *Repository) EndShift(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE shifts SET status='ENDED', ended_at=$2, available=false WHERE id=$1", id, now)
	return err
}

func (r *Repository) SetAvailable(ctx context.Context, id uuid.UUID, available bool) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE shifts SET available=$2 WHERE id=$1", id, available)
	return err
}

func (r *Repository) BumpAvailabilityVersion(ctx context.Context, id uuid.UUID) (int64, error) {
	var version int64
	err := r.tx.Executor(ctx).QueryRow(ctx, "UPDATE users SET availability_version=availability_version+1 WHERE id=$1 RETURNING availability_version", id).Scan(&version)
	return version, err
}

func (r *Repository) ExpiredShifts(ctx context.Context, buildingID uuid.UUID, now time.Time) ([]model.Shift, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, "SELECT "+shiftFields+" FROM shifts WHERE building_id=$1 AND status='ACTIVE' AND ends_at <= $2", buildingID, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.Shift, error) {
		shift, err := scanShift(row)
		if err != nil {
			return model.Shift{}, err
		}
		return *shift, nil
	})
}

const assignmentQuery = `
	SELECT a.id, a.worker_id, t.id, t.number, t.status, t.version, l.id, b.id, b.name, l.floor, l.room,
	       t.problem_type, task_problem_types(t.id,t.problem_type), t.priority, first_report.comment, a.respond_by, t.attention_reasons,
	       a.shift_id, a.cycle, t.first_started_at, a.closed_at
	FROM assignments a JOIN tasks t ON t.id=a.task_id
	JOIN locations l ON l.id=t.location_id JOIN buildings b ON b.id=l.building_id
	LEFT JOIN LATERAL (
		SELECT string_agg(comment, E'\n\n' ORDER BY created_at,id) AS comment
		FROM reports WHERE task_id=t.id AND nullif(btrim(comment),'') IS NOT NULL
	) first_report ON true
`

func scanAssignment(row pgx.Row) (*model.Assignment, error) {
	var a model.Assignment
	err := row.Scan(&a.ID, &a.WorkerID, &a.TaskID, &a.Number, &a.Status, &a.Version,
		&a.Location.ID, &a.Location.BuildingID, &a.Location.BuildingName, &a.Location.Floor, &a.Location.Room,
		&a.Problem, &a.Problems, &a.Priority, &a.Comment, &a.RespondBy, &a.AttentionReasons, &a.ShiftID, &a.Cycle, &a.FirstStartedAt, &a.ClosedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *Repository) CurrentAssignment(ctx context.Context, workerID uuid.UUID) (*model.Assignment, error) {
	return scanAssignment(r.tx.Executor(ctx).QueryRow(ctx, assignmentQuery+
		" WHERE a.worker_id=$1 AND a.closed_at IS NULL", workerID))
}

func (r *Repository) AvailableTasksForWorker(ctx context.Context, workerID, buildingID uuid.UUID) ([]model.AvailableTask, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT t.id, t.number, l.id, b.id, b.name, l.floor, l.room,
		       t.problem_type, task_problem_types(t.id,t.problem_type), t.priority, first_report.comment, t.created_at, t.status
		FROM tasks t
		JOIN locations l ON l.id = t.location_id
		JOIN buildings b ON b.id = l.building_id
		LEFT JOIN LATERAL (
			SELECT string_agg(comment, E'\n\n' ORDER BY created_at,id) AS comment
			FROM reports WHERE task_id=t.id AND nullif(btrim(comment),'') IS NOT NULL
		) first_report ON true
		WHERE t.building_id = $1 AND t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS')
		ORDER BY CASE
			WHEN t.priority='CRITICAL' THEN 1 WHEN t.priority='HIGH' THEN 2
			WHEN t.priority='MEDIUM' THEN 3 ELSE 4 END,
			t.created_at, t.id`, buildingID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.AvailableTask, error) {
		var task model.AvailableTask
		err := row.Scan(&task.ID, &task.Number, &task.Location.ID, &task.Location.BuildingID,
			&task.Location.BuildingName, &task.Location.Floor, &task.Location.Room,
			&task.Problem, &task.Problems, &task.Priority, &task.Comment, &task.CreatedAt, &task.Status)
		return task, err
	})
}

func (r *Repository) LockTaskForClaim(ctx context.Context, taskID, buildingID uuid.UUID) (*model.QueuedTask, error) {
	var task model.QueuedTask
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		SELECT t.id, t.cycle, t.retry_from,
			(SELECT a.id FROM assignments a WHERE a.task_id=t.id ORDER BY a.assigned_at DESC, a.id DESC LIMIT 1),
			EXISTS (SELECT 1 FROM assignments a WHERE a.task_id=t.id AND a.cycle=t.cycle AND a.close_reason IN ('DECLINED','TIMEOUT'))
		FROM tasks t
		WHERE t.id=$1 AND t.building_id=$2 AND t.status='CREATED'
		FOR UPDATE OF t`, taskID, buildingID).Scan(&task.ID, &task.Cycle, &task.RetryFrom, &task.PriorAssignmentID, &task.HasFailedOffer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *Repository) LockAssignment(ctx context.Context, id, workerID, buildingID uuid.UUID) (*model.Assignment, error) {
	return scanAssignment(r.tx.Executor(ctx).QueryRow(ctx, assignmentQuery+
		" WHERE a.id=$1 AND a.worker_id=$2 AND a.building_id=$3 FOR UPDATE OF a,t", id, workerID, buildingID))
}

func (r *Repository) AcceptAssignment(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE assignments SET accepted_at=$2 WHERE id=$1", id, at)
	return err
}

func (r *Repository) CloseAssignment(ctx context.Context, id uuid.UUID, reason string, at time.Time) error {
	_, err := r.tx.Executor(ctx).Exec(ctx, "UPDATE assignments SET closed_at=$2, close_reason=$3 WHERE id=$1", id, at, reason)
	return err
}

func (r *Repository) UpdateTask(ctx context.Context, id uuid.UUID, status string, at time.Time) (int64, error) {
	var version int64
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		UPDATE tasks SET status=$2, version=version+1,
			first_accepted_at=CASE WHEN $2='ACCEPTED' THEN coalesce(first_accepted_at,$3) ELSE first_accepted_at END,
			first_started_at=CASE WHEN $2='IN_PROGRESS' THEN coalesce(first_started_at,$3) ELSE first_started_at END,
			completed_at=CASE WHEN $2='COMPLETED' THEN $3 ELSE completed_at END,
			attention_reasons=CASE
				WHEN $2='CREATED' AND retry_from IS NOT NULL THEN ARRAY['CANDIDATES_EXHAUSTED']
				WHEN $2 IN ('COMPLETED','CREATED') THEN '{}' ELSE attention_reasons END
		WHERE id=$1 RETURNING version`, id, status, at).Scan(&version)
	return version, err
}

func (r *Repository) FlagAssignmentAttention(ctx context.Context, id uuid.UUID, cause string) (int64, error) {
	var version int64
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		UPDATE tasks SET version=version+1, attention_reasons=array_append(attention_reasons,$2::text)
		WHERE id=$1 RETURNING version`, id, cause).Scan(&version)
	return version, err
}

func (r *Repository) RecordTask(ctx context.Context, change model.TaskChange) error {
	actorType := "SYSTEM"
	if change.Actor != nil {
		actorType = "WORKER"
	}
	_, err := r.tx.Executor(ctx).Exec(ctx, `
		INSERT INTO task_events(task_id, assignment_id, old_status, new_status, kind, task_version, actor_type, actor_id, reason, occurred_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, change.TaskID, change.AssignmentID, change.From, change.To, change.Kind,
		change.Version, actorType, change.Actor, change.Reason, change.At)
	return err
}

func (r *Repository) Notifications(ctx context.Context, userID uuid.UUID, unread bool, offset, limit int) (model.Inbox, error) {
	rows, err := r.tx.Executor(ctx).Query(ctx, `
		SELECT n.id, n.type, n.task_id, t.number, n.assignment_id, n.created_at, n.read_at, issue.reason
		FROM notifications n JOIN tasks t ON t.id=n.task_id
		LEFT JOIN LATERAL (
			SELECT reason FROM task_events e WHERE n.type='WORKER_ISSUE'
				AND e.task_id=n.task_id AND e.assignment_id=n.assignment_id AND e.kind='ATTENTION_RAISED' AND e.reason IS NOT NULL
			ORDER BY sequence DESC LIMIT 1
		) issue ON true
		WHERE n.recipient_id=$1 AND (NOT $2::bool OR n.read_at IS NULL)
		ORDER BY n.created_at DESC, n.id DESC LIMIT $3 OFFSET $4`, userID, unread, limit+1, offset)
	if err != nil {
		return model.Inbox{}, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.Notification, error) {
		var n model.Notification
		err := row.Scan(&n.ID, &n.Type, &n.TaskID, &n.TaskNumber, &n.AssignmentID, &n.CreatedAt, &n.ReadAt, &n.Reason)
		return n, err
	})
	if err != nil {
		return model.Inbox{}, err
	}
	if items == nil {
		items = []model.Notification{}
	}
	page := model.Inbox{Items: items}
	if len(items) > limit {
		next := offset + limit
		page.Items, page.NextOffset = items[:limit], &next
	}
	return page, nil
}

func (r *Repository) ReadNotification(ctx context.Context, userID, id uuid.UUID, at time.Time) (bool, error) {
	tag, err := r.tx.Executor(ctx).Exec(ctx, `
		UPDATE notifications SET read_at=coalesce(read_at,$3) WHERE recipient_id=$1 AND id=$2`, userID, id, at)
	return tag.RowsAffected() == 1, err
}
