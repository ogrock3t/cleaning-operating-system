ALTER TABLE users
    DROP CONSTRAINT users_login_check,
    ADD CONSTRAINT users_login_check CHECK (login ~ '^[a-z0-9][a-z0-9._-]{2,63}$') NOT VALID;
