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
-- No index serves it: it is read once, at start-up. Look again if the
-- number of games in play ever makes start-up slow.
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

-- name: DeleteSeats :many
-- Returns since when the game had been waiting on each user, so that the
-- rows written in their place can keep it.
DELETE FROM game_seats
WHERE game_id = $1
RETURNING user_id, waiting_since;

-- name: InsertSeat :exec
INSERT INTO game_seats (game_id, seat, kind, user_id, joined, ai_personality, ai_difficulty, ready, waiting_since)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: SetWaiting :exec
-- Marks the game as waiting on the users given and on nobody else. A seat it
-- was already waiting on keeps its time, and a wait that begins is given the
-- instant passed.
UPDATE game_seats
SET waiting_since = CASE
        WHEN kind = 'human' AND user_id = ANY(sqlc.arg(users)::bigint[])
            THEN COALESCE(waiting_since, sqlc.arg(since)::timestamptz)
    END
WHERE game_id = sqlc.arg(game_id);

-- name: ListWaitingGames :many
-- The games waiting on a user: those with another human playing first, then
-- the longest waiting, then by id.
SELECT s.game_id
FROM game_seats s
WHERE s.user_id = $1 AND s.waiting_since IS NOT NULL
ORDER BY NOT EXISTS (
             SELECT 1 FROM game_seats o
             WHERE o.game_id = s.game_id AND o.kind = 'human' AND o.seat <> s.seat
         ),
         s.waiting_since,
         s.game_id;

-- name: ListLobbyGames :many
-- Every game not yet started or in progress, newest first, with a row for
-- each occupied seat and the name of the person on it. Every such game has
-- a seat occupied: an unstarted one is deleted when its last human leaves.
SELECT g.id, g.name, g.phase, g.host_id,
       s.seat, s.kind, s.user_id, s.joined, s.ai_personality, s.ai_difficulty,
       u.display_name
FROM games g
JOIN game_seats s ON s.game_id = g.id
LEFT JOIN users u ON u.id = s.user_id
WHERE g.phase IN ('pregame', 'bidding', 'trump_selection', 'playing')
ORDER BY g.id DESC, s.seat;
