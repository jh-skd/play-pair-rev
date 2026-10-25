-- name: CreateInvitation :one
INSERT INTO trip_invitations (
    id,
    trip_id,
    token_hash,
    created_by,
    expires_at
) VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetInvitationByTokenHash :one
SELECT *
FROM trip_invitations
WHERE token_hash = $1;
-- name: LockInvitationByTokenHash :one
SELECT *
FROM trip_invitations
WHERE token_hash = $1
FOR UPDATE;

-- name: AddTripMember :exec
INSERT INTO trip_members (trip_id, user_id)
VALUES ($1, $2)
ON CONFLICT (trip_id, user_id) DO NOTHING;

-- name: RevokeInvitation :one
UPDATE trip_invitations
SET revoked_at = COALESCE(revoked_at, sqlc.arg(revoked_at)::timestamptz)
WHERE id = sqlc.arg(id)
  AND trip_id = sqlc.arg(trip_id)
  AND created_by = sqlc.arg(created_by)
RETURNING *;
-- name: GetInvitationPreviewByTokenHash :one
SELECT
    i.trip_id,
    t.idea,
    v.payload,
    v.publisher_id,
    v.published_at,
    i.expires_at,
    i.revoked_at
FROM trip_invitations AS i
JOIN trips AS t ON t.id = i.trip_id
JOIN plan_versions AS v ON v.trip_id = i.trip_id
WHERE i.token_hash = $1;