-- name: FindReportByKey :one
SELECT id, created_at, request_fingerprint
FROM reports
WHERE qr_code_id = $1 AND idempotency_key = $2;

-- name: CreatePublicReport :one
INSERT INTO reports (
    task_id, location_id, qr_code_id, problem_type, comment, idempotency_key, request_fingerprint, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, created_at;
