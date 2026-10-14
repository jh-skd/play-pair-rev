-- name: CreateTrip :one
INSERT INTO trips (id, owner_id, idea) VALUES ($1, $2, $3) RETURNING *;

-- name: GetTrip :one
SELECT * FROM trips WHERE owner_id = $1 AND id = $2;

-- name: ListTrips :many
SELECT * FROM trips WHERE owner_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3;

-- name: UpdateIdea :one
UPDATE trips SET idea = $4, planning_state = $5, revision = revision + 1
WHERE owner_id = $1 AND id = $2 AND revision = $3 RETURNING *;
