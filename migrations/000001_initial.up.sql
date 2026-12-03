BEGIN;

CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE buildings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (btrim(name) <> ''),
    time_zone text NOT NULL CHECK (btrim(time_zone) <> '')
);

CREATE TABLE building_hours (
    building_id uuid NOT NULL REFERENCES buildings(id) ON DELETE CASCADE,
    weekday smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7),
    opens_minute smallint NOT NULL CHECK (opens_minute BETWEEN 0 AND 1439),
    closes_minute smallint NOT NULL CHECK (closes_minute BETWEEN 1 AND 1440),
    PRIMARY KEY (building_id, weekday, opens_minute),
    CHECK (opens_minute < closes_minute),
    EXCLUDE USING gist (
        building_id WITH =, weekday WITH =,
        int4range(opens_minute, closes_minute, '[)') WITH &&
    )
);

CREATE FUNCTION require_building_hours() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    checked_id uuid;
BEGIN
    IF TG_TABLE_NAME = 'buildings' THEN
        checked_id := NEW.id;
    ELSE
        checked_id := OLD.building_id;
    END IF;
    IF EXISTS (SELECT 1 FROM buildings WHERE id = checked_id)
       AND NOT EXISTS (SELECT 1 FROM building_hours WHERE building_id = checked_id) THEN
        RAISE EXCEPTION 'building % must have opening hours', checked_id USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER buildings_require_hours
    AFTER INSERT ON buildings
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION require_building_hours();

CREATE CONSTRAINT TRIGGER building_hours_require_remaining
    AFTER DELETE OR UPDATE ON building_hours
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION require_building_hours();

CREATE TABLE locations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    building_id uuid NOT NULL REFERENCES buildings(id),
    floor text NOT NULL CHECK (btrim(floor) <> ''),
    room text NOT NULL CHECK (btrim(room) <> ''),
    UNIQUE (building_id, floor, room),
    UNIQUE (id, building_id)
);

CREATE TABLE qr_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    location_id uuid NOT NULL REFERENCES locations(id),
    token text NOT NULL UNIQUE CHECK (token ~ '^[A-Za-z0-9_-]{22}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    UNIQUE (id, location_id)
);
CREATE UNIQUE INDEX qr_codes_one_current_per_location
    ON qr_codes (location_id) WHERE revoked_at IS NULL;

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    login text NOT NULL UNIQUE CHECK (login ~ '^[a-z0-9][a-z0-9._-]{2,63}$'),
    name text NOT NULL CHECK (btrim(name) <> ''),
    role text NOT NULL,
    building_id uuid REFERENCES buildings(id),
    password_hash text NOT NULL CHECK (password_hash <> ''),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((role = 'ADMIN' AND building_id IS NULL) OR (role = 'WORKER' AND building_id IS NOT NULL))
);

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    csrf_token text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at timestamptz
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE shifts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id),
    building_id uuid NOT NULL REFERENCES buildings(id),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    started_at timestamptz,
    ended_at timestamptz,
    status text NOT NULL DEFAULT 'PLANNED' CHECK (status IN ('PLANNED', 'ACTIVE', 'ENDED', 'CANCELLED')),
    available boolean NOT NULL DEFAULT false,
    UNIQUE (id, user_id, building_id),
    CHECK (starts_at < ends_at),
    CHECK (NOT available OR status = 'ACTIVE'),
    CHECK (status <> 'ACTIVE' OR (started_at IS NOT NULL AND ended_at IS NULL)),
    CHECK (status NOT IN ('PLANNED', 'CANCELLED') OR (started_at IS NULL AND ended_at IS NULL)),
    EXCLUDE USING gist (user_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
        WHERE (status <> 'CANCELLED')
);
CREATE UNIQUE INDEX shifts_one_active_per_worker ON shifts (user_id) WHERE status = 'ACTIVE';

CREATE TABLE tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    number bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    location_id uuid NOT NULL,
    building_id uuid NOT NULL,
    problem_type text NOT NULL CHECK (problem_type IN (
        'WET_FLOOR', 'HEAVY_DIRT', 'MISSING_SUPPLIES', 'FULL_BIN', 'NORMAL_DIRT', 'OTHER', 'UNSPECIFIED'
    )),
    status text NOT NULL DEFAULT 'CREATED' CHECK (status IN (
        'CREATED', 'ASSIGNED', 'ACCEPTED', 'IN_PROGRESS', 'COMPLETED', 'CANCELLED'
    )),
    priority text NOT NULL CHECK (priority IN ('CRITICAL', 'HIGH', 'MEDIUM', 'STANDARD')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    cycle integer NOT NULL DEFAULT 1 CHECK (cycle > 0),
    retry_from timestamptz,
    attention_reasons text[] NOT NULL DEFAULT '{}'
        CHECK (attention_reasons <@ ARRAY['CANDIDATES_EXHAUSTED', 'WORKER_ISSUE', 'SHIFT_ENDED_WITH_TASK']),
    created_at timestamptz NOT NULL DEFAULT now(),
    reaction_minutes integer NOT NULL CHECK (reaction_minutes > 0),
    reaction_deadline timestamptz NOT NULL CHECK (reaction_deadline > created_at),
    overdue_at timestamptz CHECK (overdue_at = reaction_deadline),
    first_accepted_at timestamptz,
    first_started_at timestamptz,
    completed_at timestamptz,
    cancelled_at timestamptz,
    FOREIGN KEY (location_id, building_id) REFERENCES locations(id, building_id),
    UNIQUE (id, location_id, problem_type),
    UNIQUE (id, building_id),
    CHECK ((status = 'COMPLETED') = (completed_at IS NOT NULL)),
    CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL))
);
CREATE UNIQUE INDEX tasks_one_active_per_location_and_type ON tasks (location_id, problem_type)
    WHERE status IN ('CREATED', 'ASSIGNED', 'ACCEPTED', 'IN_PROGRESS');
CREATE INDEX tasks_created_queue_idx ON tasks (building_id, created_at, id) WHERE status = 'CREATED';
CREATE INDEX tasks_reaction_deadline_idx ON tasks (reaction_deadline)
    WHERE first_started_at IS NULL AND overdue_at IS NULL AND status <> 'CANCELLED';

CREATE TABLE reports (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL,
    location_id uuid NOT NULL,
    qr_code_id uuid NOT NULL,
    problem_type text NOT NULL,
    comment text CHECK (char_length(comment) <= 500),
    idempotency_key uuid NOT NULL,
    request_fingerprint bytea NOT NULL CHECK (octet_length(request_fingerprint) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (task_id, location_id, problem_type) REFERENCES tasks(id, location_id, problem_type),
    FOREIGN KEY (qr_code_id, location_id) REFERENCES qr_codes(id, location_id),
    UNIQUE (qr_code_id, idempotency_key)
);
CREATE INDEX reports_task_idx ON reports (task_id, created_at, id);

CREATE TABLE assignments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL,
    building_id uuid NOT NULL,
    worker_id uuid NOT NULL,
    shift_id uuid NOT NULL,
    mode text NOT NULL CHECK (mode IN ('AUTO', 'MANUAL')),
    cycle integer NOT NULL CHECK (cycle > 0),
    assigned_at timestamptz NOT NULL,
    respond_by timestamptz NOT NULL CHECK (respond_by = assigned_at + interval '120 seconds'),
    accepted_at timestamptz CHECK (accepted_at >= assigned_at AND accepted_at < respond_by),
    closed_at timestamptz CHECK (closed_at >= assigned_at),
    close_reason text,
    FOREIGN KEY (task_id, building_id) REFERENCES tasks(id, building_id),
    FOREIGN KEY (shift_id, worker_id, building_id) REFERENCES shifts(id, user_id, building_id),
    UNIQUE (id, task_id),
    CHECK ((closed_at IS NULL) = (close_reason IS NULL))
);
CREATE UNIQUE INDEX assignments_one_open_per_task ON assignments (task_id) WHERE closed_at IS NULL;
CREATE UNIQUE INDEX assignments_one_open_per_worker ON assignments (worker_id) WHERE closed_at IS NULL;
CREATE INDEX assignments_shift_idx ON assignments (shift_id);

CREATE TABLE task_events (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    task_id uuid NOT NULL REFERENCES tasks(id),
    kind text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    task_version bigint NOT NULL CHECK (task_version > 0),
    actor_type text NOT NULL CHECK (actor_type IN ('PUBLIC', 'WORKER', 'ADMIN', 'SYSTEM')),
    actor_id uuid REFERENCES users(id),
    old_status text,
    new_status text NOT NULL,
    assignment_id uuid,
    previous_assignment_id uuid,
    reason text CHECK (char_length(reason) <= 500),
    details jsonb NOT NULL DEFAULT '{}',
    FOREIGN KEY (assignment_id, task_id) REFERENCES assignments(id, task_id),
    FOREIGN KEY (previous_assignment_id, task_id) REFERENCES assignments(id, task_id),
    CHECK ((actor_type IN ('WORKER', 'ADMIN')) = (actor_id IS NOT NULL))
);
CREATE INDEX task_events_task_idx ON task_events (task_id, sequence);

CREATE TABLE outbox_events (
    event_id uuid PRIMARY KEY,
    topic text NOT NULL,
    entity_id uuid NOT NULL,
    envelope jsonb NOT NULL CHECK (jsonb_typeof(envelope) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_events_pending_idx ON outbox_events (created_at, event_id) WHERE published_at IS NULL;

CREATE TABLE processed_events (
    consumer_name text NOT NULL,
    event_id uuid NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer_name, event_id)
);

CREATE TABLE notifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    recipient_id uuid NOT NULL REFERENCES users(id),
    task_id uuid NOT NULL REFERENCES tasks(id),
    assignment_id uuid,
    type text NOT NULL CHECK (type IN (
        'ASSIGNMENT_OFFERED', 'TASK_OVERDUE', 'CANDIDATES_EXHAUSTED', 'WORKER_ISSUE', 'SHIFT_ENDED_WITH_TASK'
    )),
    dedupe_key text NOT NULL CHECK (dedupe_key <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    FOREIGN KEY (assignment_id, task_id) REFERENCES assignments(id, task_id),
    UNIQUE (recipient_id, type, dedupe_key),
    CHECK (type NOT IN ('ASSIGNMENT_OFFERED', 'WORKER_ISSUE', 'SHIFT_ENDED_WITH_TASK') OR assignment_id IS NOT NULL)
);
CREATE UNIQUE INDEX notifications_one_assignment_offer ON notifications (assignment_id)
    WHERE type = 'ASSIGNMENT_OFFERED';
CREATE UNIQUE INDEX notifications_one_overdue_per_recipient ON notifications (recipient_id, task_id)
    WHERE type = 'TASK_OVERDUE';
CREATE INDEX notifications_inbox_idx ON notifications (recipient_id, created_at DESC, id DESC);

COMMIT;
