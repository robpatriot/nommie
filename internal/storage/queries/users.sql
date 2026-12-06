-- name: UserBySubject :one
SELECT id, email, display_name, is_admin
FROM users
WHERE subject = $1;

-- Two first sign-ins of one account may race. The second finds the row the
-- first made and gets it back, so neither fails.
-- name: InsertUser :one
INSERT INTO users (subject, email, display_name)
VALUES ($1, $2, $3)
ON CONFLICT (subject) DO UPDATE SET email = EXCLUDED.email
RETURNING id, email, display_name, is_admin;

-- name: SetUserEmail :exec
UPDATE users SET email = $2 WHERE id = $1;

-- name: SetUserAdmin :execrows
UPDATE users SET is_admin = $2 WHERE id = $1;

-- name: AdminExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE is_admin);

-- Held until the transaction ends. Everything that decides from whether an
-- admin exists takes it first, so that two instances cannot both decide from
-- the same answer.
-- name: LockAdmins :exec
SELECT pg_advisory_xact_lock(hashtext('nommie.admins'));

-- name: DisplayNames :many
SELECT id, display_name
FROM users
WHERE id = ANY(sqlc.arg(ids)::bigint[]);
