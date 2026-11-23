-- +goose Up
CREATE TABLE trip_covers (
    trip_id text PRIMARY KEY REFERENCES trips(id) ON DELETE CASCADE,
    public_id text NOT NULL UNIQUE,
    image bytea NOT NULL,
    content_type text NOT NULL,
    source_type text NOT NULL,
    source_name text NOT NULL,
    source_url text NOT NULL DEFAULT '',
    author text NOT NULL DEFAULT '',
    updated_by text NOT NULL REFERENCES users(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX trip_covers_public_idx ON trip_covers(public_id);

-- +goose Down
DROP TABLE trip_covers;
