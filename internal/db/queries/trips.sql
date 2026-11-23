-- name: CreateTrip :one
INSERT INTO trips (id, owner_id, idea) VALUES ($1, $2, $3) RETURNING *;

-- name: GetTrip :one
SELECT * FROM trips WHERE owner_id = $1 AND id = $2;

-- name: ListTrips :many
SELECT t.*,
       c.public_id AS cover_public_id,
       c.source_type AS cover_source_type,
       c.source_name AS cover_source_name,
       c.source_url AS cover_source_url,
       c.author AS cover_author,
       ti.public_id AS auto_cover_public_id,
       ti.source_page_url AS auto_cover_source_page,
       ti.author AS auto_cover_author,
       ti.license AS auto_cover_license,
       ti.provider AS auto_cover_provider,
       (p.user_id IS NOT NULL)::boolean AS pinned,
       CASE
           WHEN EXISTS (SELECT 1 FROM plan_versions AS v WHERE v.trip_id = t.id) THEN 'published'
           WHEN t.planning_state->'draft' IS NOT NULL THEN 'draft'
           ELSE 'empty'
       END AS status,
       COALESCE(
           (SELECT v.payload->'plan'->>'title' FROM plan_versions AS v WHERE v.trip_id = t.id),
           t.planning_state->'draft'->>'title',
           ''
       )::text AS title,
       COALESCE(
           (SELECT v.payload->'plan'->'destinations' FROM plan_versions AS v WHERE v.trip_id = t.id),
           t.planning_state->'draft'->'destinations',
           '[]'::jsonb
       )::jsonb AS destinations,
       COALESCE(
           (SELECT v.payload->'plan'->>'start_date' FROM plan_versions AS v WHERE v.trip_id = t.id),
           t.planning_state->'draft'->>'start_date',
           ''
       )::text AS start_date,
       COALESCE(
           (SELECT v.payload->'plan'->>'end_date' FROM plan_versions AS v WHERE v.trip_id = t.id),
           t.planning_state->'draft'->>'end_date',
           ''
       )::text AS end_date
FROM trips AS t
LEFT JOIN trip_pins AS p ON p.trip_id = t.id AND p.user_id = sqlc.arg(user_id)
LEFT JOIN trip_covers AS c ON c.trip_id = t.id
LEFT JOIN trip_images AS ti ON ti.trip_id = t.id AND ti.subject_key = 'cover' AND ti.invalidated_at IS NULL
WHERE t.owner_id = sqlc.arg(user_id)
   OR EXISTS (
       SELECT 1
       FROM trip_members AS m
       WHERE m.trip_id = t.id
         AND m.user_id = sqlc.arg(user_id)
   )
ORDER BY (p.user_id IS NOT NULL) DESC, t.updated_at DESC, t.id DESC
LIMIT sqlc.arg(page_limit)::integer
OFFSET sqlc.arg(page_offset)::integer;

-- name: PinTrip :exec
INSERT INTO trip_pins (user_id, trip_id) VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: UnpinTrip :exec
DELETE FROM trip_pins WHERE user_id = $1 AND trip_id = $2;

-- name: GetTripCover :one
SELECT * FROM trip_covers WHERE trip_id = $1;

-- name: GetTripCoverByPublicID :one
SELECT * FROM trip_covers WHERE public_id = $1;

-- name: UpsertTripCover :one
INSERT INTO trip_covers (trip_id, public_id, image, content_type, source_type, source_name, source_url, author, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (trip_id) DO UPDATE SET
    public_id = EXCLUDED.public_id,
    image = EXCLUDED.image,
    content_type = EXCLUDED.content_type,
    source_type = EXCLUDED.source_type,
    source_name = EXCLUDED.source_name,
    source_url = EXCLUDED.source_url,
    author = EXCLUDED.author,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING *;

-- name: DeleteTripCover :exec
DELETE FROM trip_covers WHERE trip_id = $1;

-- name: CoverEditAccess :one
SELECT
    (t.owner_id = sqlc.arg(user_id))::boolean AS is_owner,
    EXISTS (SELECT 1 FROM plan_versions AS v WHERE v.trip_id = t.id)::boolean AS published
FROM trips AS t
WHERE t.id = sqlc.arg(id)
  AND (
      t.owner_id = sqlc.arg(user_id)
      OR EXISTS (
          SELECT 1 FROM trip_members AS m
          WHERE m.trip_id = t.id AND m.user_id = sqlc.arg(user_id)
      )
  );

-- name: LeaveTrip :execrows
DELETE FROM trip_members WHERE trip_id = $1 AND user_id = $2;

-- name: DeleteTrip :execrows
WITH target AS (
    SELECT t.id FROM trips AS t WHERE t.id = $1 AND t.owner_id = $2
),
deleted_proposals AS (
    DELETE FROM trip_plan_proposals WHERE trip_id IN (SELECT id FROM target)
),
deleted_revisions AS (
    DELETE FROM trip_plan_revisions WHERE trip_id IN (SELECT id FROM target)
),
deleted_versions AS (
    DELETE FROM plan_versions WHERE trip_id IN (SELECT id FROM target)
),
deleted_ai_calls AS (
    DELETE FROM trip_ai_calls WHERE trip_id IN (SELECT id FROM target)
),
deleted_messages AS (
    DELETE FROM trip_discussion_messages WHERE trip_id IN (SELECT id FROM target)
),
deleted_requirements AS (
    DELETE FROM trip_member_requirements WHERE trip_id IN (SELECT id FROM target)
),
deleted_positions AS (
    DELETE FROM trip_position_events WHERE trip_id IN (SELECT id FROM target)
),
deleted_candidates AS (
    DELETE FROM trip_place_candidates WHERE trip_id IN (SELECT id FROM target)
),
deleted_events AS (
    DELETE FROM trip_negotiation_events WHERE trip_id IN (SELECT id FROM target)
),
deleted_invitations AS (
    DELETE FROM trip_invitations WHERE trip_id IN (SELECT id FROM target)
),
deleted_members AS (
    DELETE FROM trip_members WHERE trip_id IN (SELECT id FROM target)
),
deleted_pins AS (
    DELETE FROM trip_pins WHERE trip_id IN (SELECT id FROM target)
),
deleted_trip AS (
    DELETE FROM trips WHERE id IN (SELECT id FROM target) RETURNING id
)
SELECT count(*) FROM deleted_trip;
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