-- +goose Up
CREATE TABLE trip_images (
    trip_id text NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    subject_key text NOT NULL,
    public_id text NOT NULL UNIQUE,
    kind text NOT NULL,
    fingerprint text NOT NULL,
    provider text NOT NULL,
    image bytea,
    content_type text NOT NULL DEFAULT '',
    upstream_url text NOT NULL DEFAULT '',
    direct_url text NOT NULL DEFAULT '',
    source_page_url text NOT NULL,
    author text NOT NULL DEFAULT '',
    license text NOT NULL DEFAULT '',
    license_url text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    width integer NOT NULL DEFAULT 0,
    height integer NOT NULL DEFAULT 0,
    verified boolean NOT NULL DEFAULT false,
    match_kind text NOT NULL DEFAULT '',
    query_text text NOT NULL DEFAULT '',
    query_city text NOT NULL DEFAULT '',
    created_by text REFERENCES users(id),
    invalidated_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, subject_key)
);
CREATE INDEX trip_images_public_idx ON trip_images(public_id);

-- +goose Down
DROP TABLE trip_images;
