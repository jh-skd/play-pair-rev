-- +goose Up
CREATE TABLE pow_challenges (
    nonce text PRIMARY KEY,
    purpose text NOT NULL,
    user_id text REFERENCES users(id),
    difficulty integer NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz
);
CREATE INDEX pow_challenges_expires_at_idx ON pow_challenges(expires_at);

CREATE TABLE rate_windows (
    scope text NOT NULL,
    subject text NOT NULL,
    window_start timestamptz NOT NULL,
    used integer NOT NULL,
    PRIMARY KEY (scope, subject)
);

-- +goose Down
DROP TABLE rate_windows;
DROP TABLE pow_challenges;
