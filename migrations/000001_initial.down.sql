BEGIN;

DROP TABLE notifications, processed_events, outbox_events, task_events, assignments,
    reports, tasks, shifts, sessions, users, qr_codes, locations, building_hours, buildings;
DROP FUNCTION require_building_hours();

COMMIT;
