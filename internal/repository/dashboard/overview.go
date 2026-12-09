package dashboard

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (r *Repository) Overview(ctx context.Context, from, to time.Time, buildingID *uuid.UUID) (model.Overview, error) {
	var raw []byte
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		WITH tasks_in_period AS MATERIALIZED (
			SELECT id, status, problem_type, (created_at AT TIME ZONE 'Europe/Moscow')::date AS day
			FROM tasks WHERE created_at >= $1 AND created_at < $2 AND status<>'CANCELLED' AND ($3::uuid IS NULL OR building_id=$3)
		), days AS (
			SELECT calendar.day::date AS date, count(t.day) AS count
			FROM generate_series(($1::timestamptz AT TIME ZONE 'Europe/Moscow')::date,
			(($2::timestamptz AT TIME ZONE 'Europe/Moscow')::date - 1), '1 day'::interval) AS calendar(day)
			LEFT JOIN tasks_in_period t ON t.day = calendar.day::date
			GROUP BY calendar.day
		), problem_counts AS (
			SELECT problem AS type,count(*) FROM tasks_in_period t
			CROSS JOIN LATERAL unnest(task_problem_types(t.id,t.problem_type)) AS problem GROUP BY problem
		), staff_rows AS (
			SELECT u.id,u.name,u.building_id,EXISTS(
				SELECT 1 FROM shifts s WHERE s.user_id=u.id AND s.status='ACTIVE' AND s.ends_at>statement_timestamp()
			) AS on_shift, (SELECT count(*) FROM assignments a WHERE a.worker_id=u.id AND a.closed_at IS NULL) AS tasks
			FROM users u WHERE u.role='WORKER' AND u.active AND ($3::uuid IS NULL OR u.building_id=$3)
		), room_rows AS (
			SELECT l.id,l.building_id,l.floor,l.room,q.token AS qr_token FROM locations l
			LEFT JOIN qr_codes q ON q.location_id=l.id AND q.revoked_at IS NULL
			WHERE ($3::uuid IS NULL OR l.building_id=$3)
		)
		SELECT jsonb_build_object(
			'buildings',coalesce((SELECT jsonb_agg(to_jsonb(b) ORDER BY name,id) FROM (SELECT id,name FROM buildings WHERE ($3::uuid IS NULL OR id=$3)) b),'[]'::jsonb),
			'staff',coalesce((SELECT jsonb_agg(to_jsonb(s) ORDER BY name,id) FROM staff_rows s),'[]'::jsonb),
			'rooms',coalesce((SELECT jsonb_agg(to_jsonb(l) ORDER BY building_id,floor,room,id) FROM room_rows l),'[]'::jsonb),
			'statistics',jsonb_build_object(
				'total',(SELECT count(*) FROM tasks_in_period),
				'completed',(SELECT count(*) FROM tasks_in_period WHERE status='COMPLETED'),
 'active',(SELECT count(*) FROM tasks_in_period WHERE status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS')),
 'reports',(SELECT count(*) FROM reports r JOIN locations l ON l.id=r.location_id WHERE r.created_at >= $1 AND r.created_at < $2 AND ($3::uuid IS NULL OR l.building_id=$3)),
				'days',coalesce((SELECT jsonb_agg(to_jsonb(d) ORDER BY date) FROM days d),'[]'::jsonb),
				'problems',coalesce((SELECT jsonb_agg(to_jsonb(p) ORDER BY count DESC,type) FROM problem_counts p),'[]'::jsonb)
			)
		)`, from, to, buildingID).Scan(&raw)
	if err != nil {
		return model.Overview{}, err
	}
	var result model.Overview
	if err := json.Unmarshal(raw, &result); err != nil {
		return model.Overview{}, err
	}
	return result, nil
}
