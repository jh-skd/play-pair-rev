-- +goose Up
CREATE TABLE trip_negotiation_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    kind text NOT NULL,
    object_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX trip_negotiation_events_trip_id_id_idx
    ON trip_negotiation_events(trip_id, id);

CREATE TABLE trip_discussion_messages (
    id text PRIMARY KEY,
    sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    trip_id text NOT NULL REFERENCES trips(id),
    role text NOT NULL,
    author_id text REFERENCES users(id),
    content text NOT NULL,
    reference_type text,
    reference_id text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX trip_discussion_messages_trip_sequence_idx
    ON trip_discussion_messages(trip_id, sequence DESC);

CREATE TABLE trip_ai_calls (
    id text PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    requester_id text NOT NULL REFERENCES users(id),
    task text NOT NULL,
    status text NOT NULL,
    prompt_message_id text NOT NULL REFERENCES trip_discussion_messages(id),
    reply_message_id text REFERENCES trip_discussion_messages(id),
    failure_code text,
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);

CREATE INDEX trip_ai_calls_trip_created_idx
    ON trip_ai_calls(trip_id, created_at DESC);

CREATE TABLE trip_member_requirements (
    id text PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    member_id text NOT NULL REFERENCES users(id),
    strength text NOT NULL,
    status text NOT NULL,
    text text NOT NULL,
    constraint_kind text,
    constraint_value text,
    amount_minor bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    withdrawn_at timestamptz
);

CREATE INDEX trip_member_requirements_trip_status_idx
    ON trip_member_requirements(trip_id, status);

CREATE TABLE trip_position_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    member_id text NOT NULL REFERENCES users(id),
    target_type text NOT NULL,
    target_id text NOT NULL,
    stance text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX trip_position_events_current_idx
    ON trip_position_events(trip_id, target_type, target_id, member_id, id DESC);

CREATE TABLE trip_place_candidates (
    id text PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    name text NOT NULL,
    status text NOT NULL,
    source_message_ids text[] NOT NULL,
    created_by text NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    place_id text,
    place_name text,
    place_address text,
    longitude double precision,
    latitude double precision,
    place_source text,
    resolved_by text REFERENCES users(id),
    reason text,
    resolved_at timestamptz
);

CREATE INDEX trip_place_candidates_trip_created_idx
    ON trip_place_candidates(trip_id, created_at);

CREATE TABLE trip_plan_proposals (
    id text PRIMARY KEY,
    trip_id text NOT NULL REFERENCES trips(id),
    author_id text NOT NULL REFERENCES users(id),
    status text NOT NULL,
    source text NOT NULL,
    payload jsonb NOT NULL,
    problems jsonb NOT NULL DEFAULT '[]'::jsonb,
    applied_revision bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (trip_id, applied_revision)
        REFERENCES trip_plan_revisions(trip_id, revision)
);

CREATE INDEX trip_plan_proposals_trip_created_idx
    ON trip_plan_proposals(trip_id, created_at);

-- +goose Down
DROP TABLE trip_plan_proposals;
DROP TABLE trip_place_candidates;
DROP TABLE trip_position_events;
DROP TABLE trip_member_requirements;
DROP TABLE trip_ai_calls;
DROP TABLE trip_discussion_messages;
DROP TABLE trip_negotiation_events;
