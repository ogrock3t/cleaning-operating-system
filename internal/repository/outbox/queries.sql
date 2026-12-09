-- name: InsertOutboxEvent :exec
INSERT INTO outbox_events (event_id, topic, entity_id, envelope, created_at)
VALUES ($1, $2, $3, $4, $5);
