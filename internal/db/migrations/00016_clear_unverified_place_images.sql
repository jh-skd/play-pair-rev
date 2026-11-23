-- +goose Up
-- Attraction cards used to accept keyword-matched stock photos. Those were not
-- evidence that the picture showed the venue, so remove the bindings instead of
-- letting a mismatched picture become the permanent card image.
DELETE FROM trip_images WHERE kind = 'place' AND verified = false;

-- +goose Down
SELECT 1;
