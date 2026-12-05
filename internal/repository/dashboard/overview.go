package dashboard

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

func (r *Repository) Overview(ctx context.Context, from, to time.Time) (model.Overview, error) {
	var raw []byte
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		WITH tasks_in_period AS MATERIALIZED (
			SELECT status, problem_type, (created_at AT TIME ZONE 'Europe/Moscow')::date AS day
			FROM tasks WHERE created_at >= $1 AND created_at < $2
		), days AS (
			SELECT calendar.day::date AS date, count(t.day) AS count
			FROM generate_series(($1::timestamptz AT TIME ZONE 'Europe/Moscow')::date,
			(($2::timestamptz AT TIME ZONE 'Europe/Moscow')::date - 1), '1 day'::interval) AS calendar(day)
			LEFT JOIN tasks_in_period t ON t.day = calendar.day::date
			GROUP BY calendar.day
		), problem_counts AS (
			SELECT problem_type AS type,count(*) FROM tasks_in_period GROUP BY problem_type
		), staff_rows AS (
			SELECT u.id,u.name,u.building_id,EXISTS(
				SELECT 1 FROM shifts s WHERE s.user_id=u.id AND s.status='ACTIVE' AND s.ends_at>statement_timestamp()
			) AS on_shift, (SELECT count(*) FROM assignments a WHERE a.worker_id=u.id AND a.closed_at IS NULL) AS tasks
			FROM users u WHERE u.role='WORKER' AND u.active
		), room_rows AS (
			SELECT l.id,l.building_id,l.floor,l.room,q.token AS qr_token FROM locations l
			LEFT JOIN qr_codes q ON q.location_id=l.id AND q.revoked_at IS NULL
		)
		SELECT jsonb_build_object(
			'buildings',coalesce((SELECT jsonb_agg(to_jsonb(b) ORDER BY name,id) FROM (SELECT id,name FROM buildings) b),'[]'::jsonb),
			'staff',coalesce((SELECT jsonb_agg(to_jsonb(s) ORDER BY name,id) FROM staff_rows s),'[]'::jsonb),
			'rooms',coalesce((SELECT jsonb_agg(to_jsonb(l) ORDER BY building_id,floor,room,id) FROM room_rows l),'[]'::jsonb),
			'statistics',jsonb_build_object(
				'total',(SELECT count(*) FROM tasks_in_period),
				'completed',(SELECT count(*) FROM tasks_in_period WHERE status='COMPLETED'),
				'days',coalesce((SELECT jsonb_agg(to_jsonb(d) ORDER BY date) FROM days d),'[]'::jsonb),
				'problems',coalesce((SELECT jsonb_agg(to_jsonb(p) ORDER BY count DESC,type) FROM problem_counts p),'[]'::jsonb)
			)
		)`, from, to).Scan(&raw)
	if err != nil {
		return model.Overview{}, err
	}
	var result model.Overview
	if err := json.Unmarshal(raw, &result); err != nil {
		return model.Overview{}, err
	}
	return result, nil
}
