-- name: CreateTrip :one
INSERT INTO trips (id, owner_id, idea) VALUES ($1, $2, $3) RETURNING *;

-- name: GetTrip :one
SELECT * FROM trips WHERE owner_id = $1 AND id = $2;

-- name: ListTrips :many
SELECT t.*
FROM trips AS t
WHERE t.owner_id = sqlc.arg(user_id)
   OR EXISTS (
       SELECT 1
       FROM trip_members AS m
       WHERE m.trip_id = t.id
         AND m.user_id = sqlc.arg(user_id)
   )
ORDER BY t.created_at DESC, t.id DESC
LIMIT sqlc.arg(page_limit)::integer
OFFSET sqlc.arg(page_offset)::integer;
-- name: UpdateIdea :one
UPDATE trips SET idea = $4, planning_state = $5, revision = revision + 1
WHERE owner_id = $1 AND id = $2 AND revision = $3 RETURNING *;

-- name: GetAccessibleTrip :one
SELECT t.*
FROM trips AS t
WHERE t.id = sqlc.arg(id)
  AND (
      t.owner_id = sqlc.arg(user_id)
      OR EXISTS (
          SELECT 1
          FROM trip_members AS m
          WHERE m.trip_id = t.id
            AND m.user_id = sqlc.arg(user_id)
      )
  );