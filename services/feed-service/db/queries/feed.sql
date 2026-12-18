-- name: CreatePost :one
INSERT INTO posts (author_id, content, media_key)
VALUES ($1, $2, $3)
RETURNING id, author_id, content, media_key, like_count, comment_count, created_at;

-- name: GetPostByID :one
SELECT id, author_id, content, media_key, like_count, comment_count, created_at
FROM posts
WHERE id = $1;

-- name: GetPostsByIDs :many
SELECT id, author_id, content, media_key, like_count, comment_count, created_at
FROM posts
WHERE id = ANY($1::uuid[])
ORDER BY created_at DESC;

-- name: ListPostsByAuthors :many
SELECT id, author_id, content, media_key, like_count, comment_count, created_at
FROM posts
WHERE author_id = ANY($1::uuid[])
  AND created_at < $2
ORDER BY created_at DESC
LIMIT $3;

-- name: CreateComment :one
INSERT INTO comments (post_id, author_id, parent_id, content)
VALUES ($1, $2, $3, $4)
RETURNING id, post_id, author_id, parent_id, content, created_at;

-- name: IncrementCommentCount :exec
UPDATE posts
SET comment_count = comment_count + 1
WHERE id = $1;

-- name: ListCommentsByPostID :many
SELECT id, post_id, author_id, parent_id, content, created_at
FROM comments
WHERE post_id = $1
ORDER BY created_at ASC;

-- name: HasUserLikedPost :one
SELECT EXISTS (
    SELECT 1 FROM post_likes WHERE post_id = $1 AND user_id = $2
) AS liked;

-- name: InsertPostLike :exec
INSERT INTO post_likes (post_id, user_id)
VALUES ($1, $2)
ON CONFLICT (post_id, user_id) DO NOTHING;

-- name: DeletePostLike :exec
DELETE FROM post_likes
WHERE post_id = $1 AND user_id = $2;

-- name: AdjustPostLikeCount :one
UPDATE posts
SET like_count = GREATEST(like_count + sqlc.arg(delta)::int, 0)
WHERE id = sqlc.arg(id)
RETURNING id, author_id, like_count;

-- name: ListLikedPostIDsByUser :many
SELECT post_id
FROM post_likes
WHERE user_id = $1 AND post_id = ANY($2::uuid[]);

-- name: InsertOutboxEvent :one
INSERT INTO outbox (aggregate_type, aggregate_id, event_type, topic, payload)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, created_at;
