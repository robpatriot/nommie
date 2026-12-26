-- name: InsertGame :one
INSERT INTO games (name, seed, host_id, phase, join_code)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- name: GetGame :one
SELECT id, name, seed, host_id, phase, version, join_code
FROM games
WHERE id = $1;

-- name: LockGame :one
SELECT id, name, seed, host_id, phase, version, join_code
FROM games
WHERE id = $1
FOR UPDATE;

-- name: UpdateGame :execrows
-- Matches the version as well as the id, so that a change made from a stale
-- read touches no row. The end is the instant of the change, passed in,
-- because it orders the lists of finished games.
UPDATE games
SET version    = version + 1,
    host_id    = sqlc.narg(host_id),
    phase      = sqlc.arg(phase),
    started_at = CASE WHEN sqlc.arg(started)::boolean THEN now() ELSE started_at END,
    ended_at   = CASE WHEN sqlc.arg(ended)::boolean THEN sqlc.arg(at)::timestamptz ELSE ended_at END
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

-- name: RenameGame :one
-- Matches the version as UpdateGame does, so that a stale write touches no
-- row.
UPDATE games
SET name    = sqlc.arg(name),
    version = version + 1
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version)
RETURNING version;

-- name: SetJoinCode :exec
UPDATE games
SET join_code = $2
WHERE id = $1;

-- name: InsertEntry :exec
INSERT INTO game_entries (game_id, user_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: DeleteEntry :exec
DELETE FROM game_entries
WHERE game_id = $1 AND user_id = $2;

-- name: HasEntry :one
SELECT EXISTS (
    SELECT 1 FROM game_entries
    WHERE game_id = $1 AND user_id = $2
);

-- name: DeleteGame :execrows
DELETE FROM games
WHERE id = $1;

-- name: ListSeats :many
SELECT seat, kind, user_id, joined, ai_personality, ai_difficulty, ai_version_major, ai_version_minor, ai_name, ready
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
INSERT INTO game_seats (game_id, seat, kind, user_id, joined, ai_personality, ai_difficulty, ai_version_major, ai_version_minor, ai_name, ready, waiting_since)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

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
-- a seat occupied: a game is deleted when its last human leaves.
SELECT g.id, g.name, g.phase, g.host_id, g.created_at,
       (g.join_code IS NOT NULL)::boolean AS locked,
       s.seat, s.kind, s.user_id, s.joined, s.ai_personality, s.ai_difficulty, s.ai_name,
       u.display_name
FROM games g
JOIN game_seats s ON s.game_id = g.id
LEFT JOIN users u ON u.id = s.user_id
WHERE g.phase IN ('pregame', 'bidding', 'trump_selection', 'playing')
ORDER BY g.id DESC, s.seat;

-- name: CountLiveGames :one
-- The games not yet started or in progress in which a seat is the user's:
-- one they play, or one an AI player plays since they left.
SELECT count(*)
FROM game_seats s
JOIN games g ON g.id = s.game_id
WHERE s.user_id = $1
  AND g.phase IN ('pregame', 'bidding', 'trump_selection', 'playing');

-- name: InsertGameResult :exec
INSERT INTO game_results (game_id, seat, score, won)
VALUES ($1, $2, $3, $4);

-- name: ListFinishedGames :many
-- A page of the finished games a user holds a seat in, those they left
-- part-way included, newest first: by the end, then by id. A page continues
-- after the game given, or starts from the newest when none is. Each game
-- has a row for each seat, with its occupant, the name of the person on it
-- and its result. Every seat of a started game is occupied.
WITH page AS (
    SELECT g.id, g.name, g.ended_at
    FROM game_seats me
    JOIN games g ON g.id = me.game_id
    WHERE me.user_id = sqlc.arg(user_id)
      AND g.phase = 'finished'
      AND (sqlc.narg(after_id)::bigint IS NULL
           OR (g.ended_at, g.id) < (sqlc.narg(after_ended)::timestamptz, sqlc.narg(after_id)::bigint))
    ORDER BY g.ended_at DESC, g.id DESC
    LIMIT sqlc.arg(page_size)
)
SELECT p.id, p.name, p.ended_at,
       s.seat, s.kind, s.user_id, s.joined, s.ai_personality, s.ai_difficulty, s.ai_name,
       u.display_name, r.score, r.won
FROM page p
JOIN game_seats s ON s.game_id = p.id
JOIN game_results r ON r.game_id = p.id AND r.seat = s.seat
LEFT JOIN users u ON u.id = s.user_id
ORDER BY p.ended_at DESC, p.id DESC, s.seat;
