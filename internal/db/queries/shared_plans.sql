-- name: GetSharedPlanTrip :one
SELECT t.*
FROM trips AS t
JOIN plan_versions AS v ON v.trip_id = t.id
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

-- name: GetLatestSharedPlanRevision :one
SELECT *
FROM trip_plan_revisions
WHERE trip_id = $1
ORDER BY revision DESC
LIMIT 1;

-- name: LockSharedPlanTrip :one
SELECT t.*
FROM trips AS t
JOIN plan_versions AS v ON v.trip_id = t.id
WHERE t.id = sqlc.arg(id)
  AND (
      t.owner_id = sqlc.arg(user_id)
      OR EXISTS (
          SELECT 1
          FROM trip_members AS m
          WHERE m.trip_id = t.id
            AND m.user_id = sqlc.arg(user_id)
      )
  )
FOR UPDATE OF t;

-- name: AdvanceSharedPlanRevision :one
UPDATE trips
SET revision = revision + 1
WHERE id = $1
  AND revision = $2
RETURNING *;

-- name: CreateSharedPlanRevision :one
INSERT INTO trip_plan_revisions (
    trip_id,
    revision,
    payload,
    editor_id
) VALUES ($1, $2, $3, $4)
RETURNING *;