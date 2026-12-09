BEGIN;
ALTER TABLE users DROP CONSTRAINT users_check;
ALTER TABLE users ADD CONSTRAINT users_check CHECK (
    role='ADMIN' OR (role='WORKER' AND building_id IS NOT NULL)
);

COMMIT;
