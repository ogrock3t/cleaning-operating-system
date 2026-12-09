-- name: EnsureAdministrator :exec
INSERT INTO users (login, name, role, password_hash)
VALUES (sqlc.arg(login), 'Администратор CleanOps', 'ADMIN', sqlc.arg(password_hash))
ON CONFLICT (login) DO NOTHING;

-- name: GetBootstrapAccount :one
SELECT role, active FROM users WHERE login = $1;

-- name: EnsureDemoBuilding :exec
INSERT INTO buildings (id, name, time_zone)
VALUES ($1, $2, 'Europe/Moscow')
ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name
WHERE buildings.name IN ('Демо-корпус А','Демо-корпус Б');

-- name: EnsureDemoHours :exec
INSERT INTO building_hours (building_id, weekday, opens_minute, closes_minute)
SELECT sqlc.arg(building_id)::uuid, days.weekday, 0, 1440
FROM generate_series(1, 7) AS days(weekday)
WHERE NOT EXISTS (SELECT 1 FROM building_hours WHERE building_id = sqlc.arg(building_id)::uuid)
ON CONFLICT DO NOTHING;

-- name: EnsureDemoLocation :exec
INSERT INTO locations (id, building_id, floor, room)
VALUES ($1, $2, '1', $3)
ON CONFLICT (id) DO NOTHING;

-- name: EnsureDemoQR :exec
INSERT INTO qr_codes (location_id, token)
VALUES ($1, $2)
ON CONFLICT (location_id) WHERE revoked_at IS NULL DO NOTHING;

-- name: GetDemoQR :one
SELECT token FROM qr_codes WHERE location_id = $1 AND revoked_at IS NULL;

-- name: EnsureDemoWorker :exec
INSERT INTO users (id, login, name, role, building_id, password_hash)
VALUES ($1, $2, $3, 'WORKER', $4, $5)
ON CONFLICT (id) DO NOTHING;

-- name: EnsureDemoShift :exec
INSERT INTO shifts (user_id, building_id, starts_at, ends_at)
SELECT id, building_id, sqlc.arg(starts_at)::timestamptz, sqlc.arg(ends_at)::timestamptz
FROM users
WHERE users.id = sqlc.arg(user_id)::uuid AND users.role = 'WORKER' AND users.active
  AND users.building_id = sqlc.arg(building_id)::uuid
ON CONFLICT DO NOTHING;
