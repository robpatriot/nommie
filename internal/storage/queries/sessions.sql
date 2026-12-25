-- name: InsertSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at)
VALUES ($1, $2, $3, $3, $4);

-- name: SessionByTokenHash :one
SELECT s.user_id, s.created_at, s.last_seen_at, s.expires_at,
       u.email, u.display_name, u.is_admin
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- Never moves the time backwards: two calls may arrive out of order.
-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = $2
WHERE token_hash = $1 AND last_seen_at < $2;

-- name: DeleteSession :one
DELETE FROM sessions WHERE token_hash = $1
RETURNING user_id;

-- name: DeleteOtherSessions :execrows
DELETE FROM sessions
WHERE user_id = sqlc.arg(user_id) AND token_hash <> sqlc.arg(keep);

-- name: SessionTimes :many
SELECT token_hash, last_seen_at, expires_at
FROM sessions
WHERE token_hash = ANY(sqlc.arg(token_hashes)::bytea[]);

-- Removes every session past its expiry, or last used at or before the
-- given instant.
-- name: DeleteEndedSessions :exec
DELETE FROM sessions
WHERE expires_at <= sqlc.arg(now) OR last_seen_at <= sqlc.arg(unused_since);
