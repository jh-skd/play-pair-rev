-- +goose Up
CREATE TABLE ai_config (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    ai_enabled boolean NOT NULL DEFAULT true,
    account_daily integer NOT NULL DEFAULT 5,
    global_daily integer NOT NULL DEFAULT 50,
    model_calls integer NOT NULL DEFAULT 4,
    search_calls integer NOT NULL DEFAULT 3,
    pow_mode text NOT NULL DEFAULT 'registration_only',
    pow_difficulty_bits integer NOT NULL DEFAULT 18,
    updated_by text REFERENCES users(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ai_config (singleton) VALUES (true);

CREATE TABLE ai_usage (
    usage_date date NOT NULL,
    owner_id text REFERENCES users(id),
    used integer NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX ai_usage_global_idx ON ai_usage(usage_date) WHERE owner_id IS NULL;
CREATE UNIQUE INDEX ai_usage_owner_idx ON ai_usage(usage_date, owner_id) WHERE owner_id IS NOT NULL;

CREATE TABLE ai_reservations (
    id text PRIMARY KEY,
    usage_date date NOT NULL,
    owner_id text NOT NULL REFERENCES users(id),
    state text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    released_at timestamptz
);
CREATE INDEX ai_reservations_owner_idx ON ai_reservations(owner_id, usage_date);

-- +goose Down
DROP TABLE ai_reservations;
DROP TABLE ai_usage;
DROP TABLE ai_config;
