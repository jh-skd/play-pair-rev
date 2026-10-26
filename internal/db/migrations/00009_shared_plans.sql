-- +goose Up
CREATE TABLE trip_plan_revisions (
    trip_id text NOT NULL REFERENCES plan_versions(trip_id),
    revision bigint NOT NULL,
    payload jsonb NOT NULL,
    editor_id text NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, revision)
);

-- +goose Down
DROP TABLE trip_plan_revisions;
