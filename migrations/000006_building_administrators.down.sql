BEGIN;
-- Refuse rollback while building administrators exist rather than broaden their access.
ALTER TABLE users DROP CONSTRAINT users_check;
ALTER TABLE users ADD CONSTRAINT users_check CHECK (
    (role='ADMIN' AND building_id IS NULL) OR (role='WORKER' AND building_id IS NOT NULL)
);

COMMIT;
