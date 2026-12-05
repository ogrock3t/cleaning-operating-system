ALTER TABLE users
    DROP CONSTRAINT users_login_check,
    ADD CONSTRAINT users_login_check CHECK (
        char_length(login) BETWEEN 3 AND 64
        AND login ~ '^[a-z0-9][a-z0-9._-]+(@[a-z0-9][a-z0-9.-]*\.[a-z0-9]+)?$'
    );
