-- name: FindUserByEmailForUpdate :one
SELECT id, email, role, created_at FROM users WHERE email = $1 FOR UPDATE;

-- name: HasAdministrator :one
SELECT EXISTS (SELECT 1 FROM users WHERE role = 'admin');

-- name: UpdateUserRole :exec
UPDATE users SET role = $2 WHERE id = $1;

-- name: CreateAuditEvent :exec
INSERT INTO admin_audit_events (id, actor_id, actor_label, action, target, before_value, after_value)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListAuditEvents :many
SELECT id, actor_id, actor_label, action, target, before_value, after_value, created_at
FROM admin_audit_events ORDER BY created_at DESC, id DESC;
