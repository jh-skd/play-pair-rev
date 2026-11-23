-- +goose Up
CREATE TABLE trip_places (
    trip_id text NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    subject_key text NOT NULL,
    label text NOT NULL,
    kind text NOT NULL,
    fingerprint text NOT NULL,
    city text NOT NULL DEFAULT '',
    country_code text NOT NULL DEFAULT '',
    place_id text NOT NULL DEFAULT '',
    name text NOT NULL DEFAULT '',
    address text NOT NULL DEFAULT '',
    longitude double precision,
    latitude double precision,
    source text NOT NULL DEFAULT '',
    precision text NOT NULL,
    confirmed_by text REFERENCES users(id),
    resolved_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, subject_key)
);
CREATE INDEX trip_places_trip_resolved_idx ON trip_places(trip_id, resolved_at, subject_key);

-- +goose Down
DROP TABLE trip_places;
