-- name: UpsertFriendship :one
INSERT INTO friendships (user_id, friend_id, status, established_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (user_id, friend_id) DO UPDATE
SET status = CASE
        WHEN friendships.status = 'ACCEPTED' AND EXCLUDED.status = 'PENDING' THEN 'ACCEPTED'
        ELSE EXCLUDED.status
    END,
    established_at = NOW()
RETURNING user_id, friend_id, status, established_at;

-- name: AcceptPendingFriendship :one
UPDATE friendships
SET status = 'ACCEPTED', established_at = NOW()
WHERE user_id = $1 AND friend_id = $2 AND status = 'PENDING'
RETURNING user_id, friend_id, status, established_at;

-- name: DeleteFriendshipEdge :exec
DELETE FROM friendships
WHERE (user_id = $1 AND friend_id = $2)
   OR (user_id = $2 AND friend_id = $1 AND status = 'ACCEPTED');

-- name: GetFriendship :one
SELECT user_id, friend_id, status, established_at
FROM friendships
WHERE user_id = $1 AND friend_id = $2;

-- name: ListAcceptedFriends :many
SELECT friend_id, status, established_at
FROM friendships
WHERE user_id = $1 AND status = 'ACCEPTED'
ORDER BY established_at DESC;

-- name: ListPendingRequestsForUser :many
SELECT user_id, status, established_at
FROM friendships
WHERE friend_id = $1 AND status = 'PENDING'
ORDER BY established_at DESC;

-- name: ListAcceptedFollowers :many
SELECT user_id, status, established_at
FROM friendships
WHERE friend_id = $1 AND status = 'ACCEPTED'
ORDER BY established_at DESC;

-- name: InsertOutboxEvent :one
INSERT INTO outbox (aggregate_type, aggregate_id, event_type, topic, payload)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, created_at;
