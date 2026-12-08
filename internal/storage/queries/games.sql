-- name: InsertGame :one
INSERT INTO games (name, seed, host_id, phase)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- name: GetGame :one
SELECT id, name, seed, host_id, phase, version
FROM games
WHERE id = $1;

-- name: LockGame :one
SELECT id, name, seed, host_id, phase, version
FROM games
WHERE id = $1
FOR UPDATE;

-- name: UpdateGame :execrows
-- Matches the version as well as the id, so that a change made from a stale
-- read touches no row.
UPDATE games
SET version    = version + 1,
    host_id    = sqlc.narg(host_id),
    phase      = sqlc.arg(phase),
    started_at = CASE WHEN sqlc.arg(started)::boolean THEN now() ELSE started_at END,
    ended_at   = CASE WHEN sqlc.arg(ended)::boolean THEN now() ELSE ended_at END
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version);

-- name: ListStartedGamesWithAI :many
-- Whose move it is depends on the rules of play, so this does not ask.
SELECT g.id
FROM games g
WHERE g.phase IN ('bidding', 'trump_selection', 'playing')
  AND EXISTS (SELECT 1 FROM game_seats s WHERE s.game_id = g.id AND s.kind = 'ai')
ORDER BY g.id;

-- name: DeleteGame :execrows
DELETE FROM games
WHERE id = $1;

-- name: ListSeats :many
SELECT seat, kind, user_id, joined, ai_personality, ai_difficulty, ready
FROM game_seats
WHERE game_id = $1
ORDER BY seat;

-- name: DeleteSeats :exec
DELETE FROM game_seats
WHERE game_id = $1;

-- name: InsertSeat :exec
INSERT INTO game_seats (game_id, seat, kind, user_id, joined, ai_personality, ai_difficulty, ready)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);
