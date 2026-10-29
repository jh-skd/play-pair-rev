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

-- After V1, only successful shared saves advance the trip revision and each
-- appends a snapshot. V1 is therefore one before the earliest edit, or current
-- when no edits exist. Derive it without duplicating publication metadata.
-- name: ListSharedPlanHistory :many
WITH snapshots AS (
    SELECT v.trip_id,
           COALESCE(
               (SELECT min(r.revision) - 1 FROM trip_plan_revisions AS r WHERE r.trip_id = v.trip_id),
               t.revision
           )::bigint AS revision,
           v.payload, v.publisher_id AS editor_id, v.published_at AS created_at
    FROM plan_versions AS v
    JOIN trips AS t ON t.id = v.trip_id
    WHERE v.trip_id = sqlc.arg(trip_id)
    UNION ALL
    SELECT trip_id, revision, payload, editor_id, created_at
    FROM trip_plan_revisions
    WHERE trip_id = sqlc.arg(trip_id)
)
SELECT trip_id, revision, payload, editor_id, created_at
FROM snapshots
WHERE sqlc.arg(before_revision)::bigint = 0 OR revision < sqlc.arg(before_revision)
ORDER BY revision DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: GetSharedPlanSnapshotByRevision :one
SELECT r.trip_id, r.revision, r.payload, r.editor_id, r.created_at
FROM trip_plan_revisions AS r
WHERE r.trip_id = sqlc.arg(trip_id)
  AND r.revision = sqlc.arg(target_revision)
UNION ALL
SELECT v.trip_id,
       COALESCE(
           (SELECT min(r2.revision) - 1 FROM trip_plan_revisions AS r2 WHERE r2.trip_id = v.trip_id),
           t.revision
       )::bigint AS revision,
       v.payload, v.publisher_id AS editor_id, v.published_at AS created_at
FROM plan_versions AS v
JOIN trips AS t ON t.id = v.trip_id
WHERE v.trip_id = sqlc.arg(trip_id)
  AND COALESCE(
      (SELECT min(r3.revision) - 1 FROM trip_plan_revisions AS r3 WHERE r3.trip_id = v.trip_id),
      t.revision
  ) = sqlc.arg(target_revision)
LIMIT 1;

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
