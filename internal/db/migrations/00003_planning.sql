-- +goose Up
ALTER TABLE trips ADD COLUMN planning_state jsonb NOT NULL DEFAULT '{"messages":[],"confirmed_assumptions":[]}';
CREATE TABLE plan_versions (
    trip_id text PRIMARY KEY REFERENCES trips(id),
    publisher_id text NOT NULL REFERENCES users(id),
    payload jsonb NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE plan_versions;
ALTER TABLE trips DROP COLUMN planning_state;
