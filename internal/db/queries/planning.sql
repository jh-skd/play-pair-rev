-- name: LockTrip :one
SELECT * FROM trips WHERE owner_id = $1 AND id = $2 FOR UPDATE;

-- name: SavePlanning :one
UPDATE trips SET planning_state = $3, revision = revision + 1
WHERE owner_id = $1 AND id = $2 RETURNING *;

-- name: GetVersion :one
SELECT * FROM plan_versions WHERE trip_id = $1;

-- name: CreateVersion :one
INSERT INTO plan_versions (trip_id, publisher_id, payload, published_at) VALUES ($1, $2, $3, $4) RETURNING *;
