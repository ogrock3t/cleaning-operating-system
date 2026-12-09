BEGIN;

-- Reports keep their own problem type even when several types share one task.
ALTER TABLE reports DROP CONSTRAINT reports_task_id_location_id_problem_type_fkey;
ALTER TABLE tasks ADD CONSTRAINT tasks_id_location_id_key UNIQUE (id, location_id);
ALTER TABLE reports ADD CONSTRAINT reports_task_location_fkey
    FOREIGN KEY (task_id, location_id) REFERENCES tasks(id, location_id);
ALTER TABLE reports ADD CONSTRAINT reports_problem_type_check CHECK (problem_type IN (
    'WET_FLOOR','HEAVY_DIRT','MISSING_SUPPLIES','FULL_BIN','NORMAL_DIRT','OTHER','UNSPECIFIED'
));

-- Keep work already in progress, otherwise keep the oldest task number.
-- Historical assignments and events stay on their original task for audit.
CREATE TEMP TABLE room_task_merge ON COMMIT DROP AS
SELECT id AS source_id, status AS old_status,
    first_value(id) OVER (
        PARTITION BY location_id ORDER BY
        CASE status WHEN 'IN_PROGRESS' THEN 0 WHEN 'ACCEPTED' THEN 1 WHEN 'ASSIGNED' THEN 2 ELSE 3 END,
        number
    ) AS target_id
FROM tasks WHERE status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS');

CREATE TEMP TABLE merged_room_policy ON COMMIT DROP AS
SELECT m.target_id, min(t.created_at) AS created_at, min(t.reaction_deadline) AS deadline,
    min(t.reaction_minutes) AS minutes,
    (array_agg(t.priority ORDER BY array_position(ARRAY['CRITICAL','HIGH','MEDIUM','STANDARD'],t.priority)))[1] AS priority,
    bool_or(t.overdue_at IS NOT NULL) AS overdue
FROM room_task_merge m JOIN tasks t ON t.id=m.source_id
GROUP BY m.target_id HAVING count(*)>1;

UPDATE reports r SET task_id=m.target_id
FROM room_task_merge m WHERE r.task_id=m.source_id AND m.source_id<>m.target_id;

UPDATE assignments a SET closed_at=greatest(statement_timestamp(),a.assigned_at), close_reason='MERGED'
FROM room_task_merge m WHERE a.task_id=m.source_id AND m.source_id<>m.target_id AND a.closed_at IS NULL;

UPDATE tasks t SET status='CANCELLED',cancelled_at=statement_timestamp(),version=version+1
FROM room_task_merge m WHERE t.id=m.source_id AND m.source_id<>m.target_id;

INSERT INTO task_events(task_id,kind,task_version,actor_type,old_status,new_status,details)
SELECT t.id,'MERGED',t.version,'SYSTEM',m.old_status,'CANCELLED',jsonb_build_object('merged_into',m.target_id)
FROM room_task_merge m JOIN tasks t ON t.id=m.source_id WHERE m.source_id<>m.target_id;

UPDATE tasks t SET priority=p.priority,reaction_minutes=p.minutes,reaction_deadline=p.deadline,
    overdue_at=CASE WHEN p.overdue THEN p.deadline ELSE NULL END,
    created_at=p.created_at,version=version+1
FROM merged_room_policy p WHERE t.id=p.target_id;

INSERT INTO task_events(task_id,kind,task_version,actor_type,old_status,new_status,details)
SELECT t.id,'REPORTS_MERGED',t.version,'SYSTEM',t.status,t.status,
    jsonb_build_object('merged_tasks',(SELECT jsonb_agg(source_id ORDER BY source_id)
        FROM room_task_merge WHERE target_id=t.id AND source_id<>target_id))
FROM tasks t JOIN merged_room_policy p ON t.id=p.target_id;

DROP INDEX tasks_one_active_per_location_and_type;
CREATE UNIQUE INDEX tasks_one_active_per_location ON tasks(location_id)
    WHERE status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS');

-- Preserve order of first mention, omit the empty selection once a real type exists.
CREATE FUNCTION task_problem_types(task uuid, fallback text) RETURNS text[]
LANGUAGE sql STABLE AS $$
    SELECT coalesce(array_agg(problem_type ORDER BY first_seen,problem_type),ARRAY[fallback])
    FROM (
        SELECT problem_type,min(created_at) AS first_seen FROM reports WHERE task_id=task
        GROUP BY problem_type
    ) types
    WHERE problem_type<>'UNSPECIFIED'
       OR NOT EXISTS(SELECT 1 FROM reports WHERE task_id=task AND problem_type<>'UNSPECIFIED');
$$;

COMMIT;
