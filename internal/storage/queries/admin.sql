-- name: UserIsAdmin :one
SELECT is_admin FROM users WHERE id = $1;

-- name: AdminUserByID :one
SELECT id, email, display_name, is_admin, created_at
FROM users
WHERE id = $1;

-- A page of the users whose display name or email holds the query, without
-- regard to case, newest account first. An empty query matches everyone.
-- strpos takes the query as plain text, so nothing in it is a pattern. It
-- reads every user's row, which at this site's size needs no index.
-- name: SearchUsers :many
SELECT id, email, display_name, is_admin, created_at
FROM users
WHERE (sqlc.arg(query)::text = ''
       OR strpos(lower(display_name), lower(sqlc.arg(query)::text)) > 0
       OR strpos(lower(email), lower(sqlc.arg(query)::text)) > 0)
  AND (sqlc.narg(after_id)::bigint IS NULL OR id < sqlc.narg(after_id)::bigint)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: InsertAdminAudit :exec
INSERT INTO admin_audit (at, action, actor_id, target_user_id, game_id, game_name, game_phase)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- A page of the audit log, newest entry first, with the actor and the
-- target as they are now.
-- name: ListAdminAudit :many
SELECT a.id, a.at, a.action,
       a.actor_id, actor.display_name AS actor_display_name, actor.is_admin AS actor_is_admin,
       a.target_user_id, target.display_name AS target_display_name, target.is_admin AS target_is_admin,
       a.game_id, a.game_name, a.game_phase
FROM admin_audit a
LEFT JOIN users actor ON actor.id = a.actor_id
LEFT JOIN users target ON target.id = a.target_user_id
WHERE sqlc.narg(after_id)::bigint IS NULL OR a.id < sqlc.narg(after_id)::bigint
ORDER BY a.id DESC
LIMIT sqlc.arg(page_size);

-- name: LastDeployReport :one
SELECT finished_at, started_by, exit_code, tag, version, status,
       held_at, held_version, held_reason
FROM deploy_report;
