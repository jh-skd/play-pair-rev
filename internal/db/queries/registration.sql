-- name: CreateRegistrationCode :exec
INSERT INTO registration_codes (id, code_hash, state, created_by, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListRegistrationCodes :many
SELECT id, state, created_by, created_at, expires_at, used_by, used_at
FROM registration_codes ORDER BY created_at DESC, id DESC;

-- name: RevokeRegistrationCode :execrows
UPDATE registration_codes SET state = 'revoked'
WHERE id = $1 AND state = 'available' AND expires_at > $2;

-- name: ConsumeRegistrationCode :one
UPDATE registration_codes SET state = 'consumed', used_by = $2, used_at = $3
WHERE code_hash = $1 AND state = 'available' AND expires_at > $3
RETURNING id;
