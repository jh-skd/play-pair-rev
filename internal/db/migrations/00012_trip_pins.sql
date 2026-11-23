-- +goose Up
CREATE TABLE trip_pins (
    user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    trip_id text NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    pinned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, trip_id)
);
CREATE INDEX trip_pins_user_pinned_idx ON trip_pins(user_id, pinned_at DESC, trip_id DESC);

-- +goose Down
DROP TABLE trip_pins;
