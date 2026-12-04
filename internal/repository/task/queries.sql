-- name: LockActiveTaskByLocationAndType :one
SELECT id, status, version
FROM tasks
WHERE location_id = $1 AND problem_type = $2
  AND status IN ('CREATED', 'ASSIGNED', 'ACCEPTED', 'IN_PROGRESS')
FOR UPDATE;

-- name: CreateTaskFromReport :one
INSERT INTO tasks (
    location_id, building_id, problem_type, priority, reaction_minutes, reaction_deadline, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, status, version;

-- name: RecordPublicReport :exec
INSERT INTO task_events (
    task_id, kind, occurred_at, task_version, actor_type, old_status, new_status, details
)
VALUES (
    sqlc.arg(task_id), sqlc.arg(kind), sqlc.arg(occurred_at), sqlc.arg(task_version), 'PUBLIC',
    sqlc.narg(old_status), sqlc.arg(new_status), jsonb_build_object('report_id', sqlc.arg(report_id)::uuid)
);
