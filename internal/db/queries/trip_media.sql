-- name: ListTripPlaces :many
SELECT * FROM trip_places WHERE trip_id = $1 ORDER BY created_at, subject_key;

-- name: GetTripPlace :one
SELECT * FROM trip_places WHERE trip_id = $1 AND subject_key = $2;

-- name: UpsertTripPlace :one
INSERT INTO trip_places (
    trip_id, subject_key, label, kind, fingerprint, city, country_code,
    place_id, name, address, longitude, latitude, source, precision, confirmed_by, resolved_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, now())
ON CONFLICT (trip_id, subject_key) DO UPDATE SET
    label = EXCLUDED.label,
    kind = EXCLUDED.kind,
    fingerprint = EXCLUDED.fingerprint,
    city = EXCLUDED.city,
    country_code = EXCLUDED.country_code,
    place_id = EXCLUDED.place_id,
    name = EXCLUDED.name,
    address = EXCLUDED.address,
    longitude = EXCLUDED.longitude,
    latitude = EXCLUDED.latitude,
    source = EXCLUDED.source,
    precision = EXCLUDED.precision,
    confirmed_by = EXCLUDED.confirmed_by,
    resolved_at = EXCLUDED.resolved_at,
    updated_at = now()
RETURNING *;

-- name: ListTripImages :many
SELECT * FROM trip_images WHERE trip_id = $1 ORDER BY created_at, subject_key;

-- name: GetTripImage :one
SELECT * FROM trip_images WHERE trip_id = $1 AND subject_key = $2;

-- name: GetTripImageByPublicID :one
SELECT * FROM trip_images WHERE public_id = $1;

-- name: UpsertTripImage :one
INSERT INTO trip_images (
    trip_id, subject_key, public_id, kind, fingerprint, provider, image, content_type,
    upstream_url, direct_url, source_page_url, author, license, license_url, title,
    width, height, verified, match_kind, query_text, query_city, created_by
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
ON CONFLICT (trip_id, subject_key) DO UPDATE SET
    public_id = EXCLUDED.public_id,
    kind = EXCLUDED.kind,
    fingerprint = EXCLUDED.fingerprint,
    provider = EXCLUDED.provider,
    image = EXCLUDED.image,
    content_type = EXCLUDED.content_type,
    upstream_url = EXCLUDED.upstream_url,
    direct_url = EXCLUDED.direct_url,
    source_page_url = EXCLUDED.source_page_url,
    author = EXCLUDED.author,
    license = EXCLUDED.license,
    license_url = EXCLUDED.license_url,
    title = EXCLUDED.title,
    width = EXCLUDED.width,
    height = EXCLUDED.height,
    verified = EXCLUDED.verified,
    match_kind = EXCLUDED.match_kind,
    query_text = EXCLUDED.query_text,
    query_city = EXCLUDED.query_city,
    created_by = EXCLUDED.created_by,
    invalidated_at = NULL,
    updated_at = now()
RETURNING *;

-- name: SetTripImageContent :exec
UPDATE trip_images
SET image = $2, content_type = $3, updated_at = now()
WHERE public_id = $1;

-- name: InvalidateTripImage :exec
UPDATE trip_images SET invalidated_at = now(), updated_at = now() WHERE public_id = $1;

-- name: DeleteTripImage :exec
DELETE FROM trip_images WHERE trip_id = $1 AND subject_key = $2;
