-- +goose Up
ALTER TABLE users ADD COLUMN role text NOT NULL DEFAULT 'member';
CREATE TABLE admin_audit_events (
    id text PRIMARY KEY,
    actor_id text REFERENCES users(id),
    actor_label text NOT NULL,
    action text NOT NULL,
    target text NOT NULL,
    before_value jsonb NOT NULL,
    after_value jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_audit_events_created_at_idx ON admin_audit_events(created_at);

-- +goose Down
DROP TABLE admin_audit_events;
ALTER TABLE users DROP COLUMN role;
