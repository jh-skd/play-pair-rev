-- +goose Up
CREATE TABLE trip_members (
    trip_id text NOT NULL REFERENCES trips(id),
    user_id text NOT NULL REFERENCES users(id),
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, user_id)
);

CREATE INDEX trip_members_user_id_idx
    ON trip_members(user_id);

CREATE TABLE trip_invitations (
    id text PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    token_hash bytea NOT NULL UNIQUE,
    created_by text NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);

CREATE INDEX trip_invitations_trip_id_idx
    ON trip_invitations(trip_id);

-- +goose Down
DROP TABLE trip_invitations;
DROP TABLE trip_members;
