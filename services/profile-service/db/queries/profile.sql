-- name: CreateProfileIfNotExists :exec
INSERT INTO user_profiles (user_id, username, display_name)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetProfileByUserID :one
SELECT user_id, username, display_name, bio, avatar_url, photos, updated_at
FROM user_profiles
WHERE user_id = $1;

-- name: BatchGetProfilesByUserIDs :many
SELECT user_id, username, display_name, bio, avatar_url, photos, updated_at
FROM user_profiles
WHERE user_id = ANY($1::uuid[]);

-- name: UpdateProfile :one
UPDATE user_profiles
SET
    display_name = CASE WHEN sqlc.arg(display_name)::text <> '' THEN sqlc.arg(display_name)::text ELSE display_name END,
    bio = CASE WHEN sqlc.arg(bio)::text <> '' THEN sqlc.arg(bio)::text ELSE bio END,
    avatar_url = CASE WHEN sqlc.arg(avatar_key)::text <> '' THEN sqlc.arg(avatar_key)::text ELSE avatar_url END,
    photos = CASE
        WHEN sqlc.arg(add_photo_key)::text <> '' AND NOT (sqlc.arg(add_photo_key)::text = ANY(photos))
        THEN array_append(photos, sqlc.arg(add_photo_key)::text)
        ELSE photos
    END,
    updated_at = NOW()
WHERE user_id = sqlc.arg(user_id)
RETURNING user_id, username, display_name, bio, avatar_url, photos, updated_at;
