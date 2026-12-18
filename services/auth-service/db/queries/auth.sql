-- name: CreateUser :one
INSERT INTO users (email, username, password_hash, roles)
VALUES ($1, $2, $3, $4)
RETURNING id, email, username, password_hash, roles, created_at;

-- name: GetUserByEmail :one
SELECT id, email, username, password_hash, roles, created_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, username, password_hash, roles, created_at
FROM users
WHERE id = $1;

-- name: InsertRefreshToken :one
INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, token_hash, expires_at, revoked, created_at;

-- name: GetRefreshTokenByHash :one
SELECT id, user_id, token_hash, expires_at, revoked, created_at
FROM refresh_tokens
WHERE token_hash = $1;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens
SET revoked = TRUE
WHERE id = $1;

-- name: InsertOutboxEvent :one
INSERT INTO outbox (aggregate_type, aggregate_id, event_type, topic, payload)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, created_at;
