-- name: LockAIConfig :one
SELECT * FROM ai_config WHERE singleton = true FOR UPDATE;

-- name: GetAIConfig :one
SELECT * FROM ai_config WHERE singleton = true;

-- name: UpdateAIConfig :one
UPDATE ai_config SET ai_enabled = $1, account_daily = $2, global_daily = $3,
    model_calls = $4, search_calls = $5, pow_mode = $6, pow_difficulty_bits = $7,
    updated_by = $8, updated_at = now()
WHERE singleton = true
RETURNING *;

-- name: LockOwnerUsage :one
INSERT INTO ai_usage (usage_date, owner_id, used) VALUES ($1, $2, 0)
ON CONFLICT (usage_date, owner_id) WHERE owner_id IS NOT NULL DO UPDATE SET used = ai_usage.used
RETURNING used;

-- name: LockGlobalUsage :one
INSERT INTO ai_usage (usage_date, owner_id, used) VALUES ($1, NULL, 0)
ON CONFLICT (usage_date) WHERE owner_id IS NULL DO UPDATE SET used = ai_usage.used
RETURNING used;

-- name: IncrementOwnerUsage :exec
UPDATE ai_usage SET used = used + 1 WHERE usage_date = $1 AND owner_id = $2;

-- name: IncrementGlobalUsage :exec
UPDATE ai_usage SET used = used + 1 WHERE usage_date = $1 AND owner_id IS NULL;

-- name: CreateAIReservation :exec
INSERT INTO ai_reservations (id, usage_date, owner_id, state) VALUES ($1, $2, $3, 'reserved');

-- name: ReleaseAIReservation :execrows
UPDATE ai_reservations SET state = 'released', released_at = now()
WHERE id = $1 AND state = 'reserved';

-- name: FindAIConfigForUpdate :one
SELECT * FROM ai_config WHERE singleton = true FOR UPDATE;
