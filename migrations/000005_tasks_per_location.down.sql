BEGIN;
-- Merged history cannot be split automatically. Refuse an incompatible rollback
-- rather than lose reports or silently associate them with the wrong problem.
ALTER TABLE reports ADD CONSTRAINT reports_task_id_location_id_problem_type_fkey
    FOREIGN KEY (task_id, location_id, problem_type) REFERENCES tasks(id, location_id, problem_type);
DROP FUNCTION task_problem_types(uuid,text);
DROP INDEX tasks_one_active_per_location;
CREATE UNIQUE INDEX tasks_one_active_per_location_and_type ON tasks(location_id,problem_type)
    WHERE status IN ('CREATED','ASSIGNED','ACCEPTED','IN_PROGRESS');
ALTER TABLE reports DROP CONSTRAINT reports_task_location_fkey;
ALTER TABLE reports DROP CONSTRAINT reports_problem_type_check;
ALTER TABLE tasks DROP CONSTRAINT tasks_id_location_id_key;
COMMIT;
