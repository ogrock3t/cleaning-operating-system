BEGIN;
CREATE TABLE push_vapid_keys (
 id boolean PRIMARY KEY DEFAULT true CHECK(id),
 public_key text NOT NULL,
 private_key text NOT NULL
);
CREATE TABLE push_subscriptions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 user_id uuid NOT NULL REFERENCES users(id),
 session_id uuid NOT NULL REFERENCES sessions(id),
 endpoint text NOT NULL UNIQUE CHECK(length(endpoint)<=2048),
 p256dh text NOT NULL,
 auth text NOT NULL,
 public_key text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 disabled_at timestamptz
);
CREATE INDEX push_subscriptions_user_idx ON push_subscriptions(user_id) WHERE disabled_at IS NULL;
CREATE TABLE push_deliveries (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 event_id uuid NOT NULL,
 subscription_id uuid NOT NULL REFERENCES push_subscriptions(id),
 user_id uuid NOT NULL REFERENCES users(id),
 task_id uuid REFERENCES tasks(id),
 assignment_id uuid REFERENCES assignments(id),
 kind text NOT NULL CHECK(kind IN ('TASK_CREATED','TASK_ASSIGNED','TEST')),
 state text NOT NULL DEFAULT 'PENDING' CHECK(state IN ('PENDING','SENT','FAILED','CANCELLED')),
 attempts integer NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL,
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz,
 lease_id uuid,
 sent_at timestamptz,
 last_status integer,
 UNIQUE(subscription_id,event_id)
);
CREATE INDEX push_deliveries_due_idx ON push_deliveries(next_attempt_at) WHERE state='PENDING';
CREATE INDEX push_deliveries_user_idx ON push_deliveries(user_id,created_at);
COMMIT;
