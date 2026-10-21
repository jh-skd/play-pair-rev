-- name: CreatePoWChallenge :exec
INSERT INTO pow_challenges (nonce, purpose, user_id, difficulty, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: LockPoWChallenge :one
SELECT * FROM pow_challenges WHERE nonce = $1 FOR UPDATE;

-- name: ConsumePoWChallenge :execrows
UPDATE pow_challenges SET consumed_at = $2
WHERE nonce = $1 AND consumed_at IS NULL AND expires_at > $2;

-- name: TakeRateWindow :one
INSERT INTO rate_windows (scope, subject, window_start, used) VALUES ($1, $2, $3, 1)
ON CONFLICT (scope, subject) DO UPDATE SET
    used = CASE WHEN rate_windows.window_start < $3 THEN 1 ELSE rate_windows.used + 1 END,
    window_start = CASE WHEN rate_windows.window_start < $3 THEN $3 ELSE rate_windows.window_start END
RETURNING used, window_start;
