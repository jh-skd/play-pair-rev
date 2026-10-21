-- +goose Up
CREATE TABLE registration_codes (
    id text PRIMARY KEY,
    code_hash bytea NOT NULL UNIQUE,
    state text NOT NULL,
    created_by text NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_by text UNIQUE REFERENCES users(id),
    used_at timestamptz
);

CREATE INDEX registration_codes_state_expires_at_idx ON registration_codes(state, expires_at);

-- +goose Down
DROP TABLE registration_codes;
