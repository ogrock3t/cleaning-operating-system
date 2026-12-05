package dashboard

import (
	"context"
	"encoding/json"

	"github.com/ogrock3t/cleaning-operating-system/internal/infra/postgres/transaction"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type Repository struct {
	tx *transaction.Manager
}

func New(tx *transaction.Manager) *Repository {
	return &Repository{tx: tx}
}

func (r *Repository) Dashboard(ctx context.Context, filter model.DashboardFilter) (model.Dashboard, error) {
	var result model.Dashboard
	var items []byte
	err := r.tx.Executor(ctx).QueryRow(ctx, `
		WITH matching AS MATERIALIZED (
			SELECT t.id,t.number,t.problem_type,t.priority,t.status,t.created_at,
				b.name AS building,l.floor,l.room,
				t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS') AS active,
				t.status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS')
					AND (t.overdue_at IS NOT NULL OR coalesce(t.first_started_at,statement_timestamp()) > t.reaction_deadline) AS overdue
			FROM tasks t
			JOIN locations l ON l.id=t.location_id
			JOIN buildings b ON b.id=l.building_id
			WHERE ($1::timestamptz IS NULL OR t.created_at >= $1)
				AND ($2::timestamptz IS NULL OR t.created_at < $2)
				AND ($3 = '' OR strpos(lower(concat_ws(' ',t.number,b.name,l.room,l.floor)),
					lower(ltrim($3::text,'#№'))) > 0)
				AND ($7::uuid IS NULL OR b.id = $7)
				AND ($8 = '' OR t.problem_type = $8)
		), totals AS (
			SELECT count(*) AS total,
				count(*) FILTER (WHERE status='CREATED') AS new,
				count(*) FILTER (WHERE status IN ('ASSIGNED','ACCEPTED','IN_PROGRESS')) AS working,
				count(*) FILTER (WHERE status='COMPLETED') AS completed,
				count(*) FILTER (WHERE active) AS active,
				count(*) FILTER (WHERE overdue) AS overdue
			FROM matching
		), filtered AS MATERIALIZED (
			SELECT * FROM matching WHERE $4 = 'all'
				OR ($4='active' AND active)
				OR ($4='overdue' AND overdue)
				OR ($4='new' AND status='CREATED')
				OR ($4='working' AND status IN ('ASSIGNED','ACCEPTED','IN_PROGRESS'))
				OR ($4='completed' AND status='COMPLETED')
		), page AS (
			SELECT number, building, floor, room, problem_type, priority, status, created_at,
				(SELECT count(*) FROM reports WHERE task_id=filtered.id) AS report_count,
				(SELECT comment FROM reports WHERE task_id=filtered.id ORDER BY created_at,id LIMIT 1) AS comment,
				(SELECT u.name FROM assignments a JOIN users u ON u.id=a.worker_id
				 WHERE a.task_id=filtered.id AND (a.closed_at IS NULL OR filtered.status='COMPLETED')
				 ORDER BY a.assigned_at DESC, a.id DESC LIMIT 1) AS worker_name
			FROM filtered
			ORDER BY CASE WHEN $9::boolean THEN created_at END ASC,
				CASE WHEN NOT $9 THEN created_at END DESC,
				CASE WHEN $9 THEN number END ASC,
				CASE WHEN NOT $9 THEN number END DESC
			LIMIT $5 OFFSET $6
		)
		SELECT total,new,working,completed,active,overdue,(SELECT count(*) FROM filtered),
			coalesce((SELECT jsonb_agg(to_jsonb(page)
				ORDER BY CASE WHEN $9 THEN created_at END ASC,
					CASE WHEN NOT $9 THEN created_at END DESC,
					CASE WHEN $9 THEN number END ASC,
					CASE WHEN NOT $9 THEN number END DESC) FROM page),'[]'::jsonb)
		FROM totals`, filter.From, filter.To, filter.Location, filter.Status, filter.Limit+1, filter.Offset,
		filter.BuildingID, filter.ProblemType, filter.OldestFirst).
		Scan(&result.Counts.Total, &result.Counts.New, &result.Counts.Working, &result.Counts.Completed,
			&result.Counts.Active, &result.Counts.Overdue, &result.Matched, &items)
	if err != nil {
		return model.Dashboard{}, err
	}
	if err := json.Unmarshal(items, &result.Items); err != nil {
		return model.Dashboard{}, err
	}
	if len(result.Items) > filter.Limit {
		next := filter.Offset + filter.Limit
		result.Items, result.NextOffset = result.Items[:filter.Limit], &next
	}
	return result, nil
}
