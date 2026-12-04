-- name: FindCurrentQR :one
SELECT sqlc.embed(qr_codes), sqlc.embed(locations), buildings.name AS building_name
FROM qr_codes
JOIN locations ON locations.id = qr_codes.location_id
JOIN buildings ON buildings.id = locations.building_id
WHERE qr_codes.token = $1 AND qr_codes.revoked_at IS NULL;

-- name: LockCurrentQR :one
SELECT sqlc.embed(qr_codes), sqlc.embed(locations), buildings.name AS building_name
FROM qr_codes
JOIN locations ON locations.id = qr_codes.location_id
JOIN buildings ON buildings.id = locations.building_id
WHERE qr_codes.token = $1 AND qr_codes.revoked_at IS NULL
FOR UPDATE OF qr_codes;

-- name: GetPublicBuildingHours :many
SELECT buildings.time_zone, weekday, opens_minute, closes_minute
FROM buildings
JOIN building_hours ON building_hours.building_id = buildings.id
WHERE buildings.id = $1
ORDER BY weekday, opens_minute;
