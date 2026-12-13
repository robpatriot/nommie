-- name: InsertRound :exec
INSERT INTO rounds (game_id, number, dealer)
VALUES ($1, $2, $3);

-- name: SetTrump :execrows
UPDATE rounds
SET trump = $3
WHERE game_id = $1 AND number = $2 AND trump IS NULL;

-- name: InsertStandInTrump :exec
INSERT INTO stand_in_trumps (game_id, round, seat)
VALUES ($1, $2, $3);

-- name: ListRounds :many
SELECT number, dealer, trump
FROM rounds
WHERE game_id = $1
ORDER BY number;

-- name: InsertBid :exec
INSERT INTO bids (game_id, round, position, seat, tricks)
VALUES ($1, $2, $3, $4, $5);

-- name: InsertStandInBid :exec
INSERT INTO stand_in_bids (game_id, round, seat)
VALUES ($1, $2, $3);

-- name: ListBids :many
SELECT round, position, seat, tricks
FROM bids
WHERE game_id = $1
ORDER BY round, position;

-- name: InsertTrick :exec
INSERT INTO tricks (game_id, round, number, leader)
VALUES ($1, $2, $3, $4);

-- name: SetTrickWinner :execrows
UPDATE tricks
SET winner = $4
WHERE game_id = $1 AND round = $2 AND number = $3 AND winner IS NULL;

-- name: ListLatestRoundTricks :many
-- The tricks of the latest round stored for the game. The loader's queries
-- are sent together, so none can be given a round that another found.
-- The subquery is given the game's id and not the outer row's: it is then
-- run once, where one tied to the outer row is run for every row.
SELECT t.number, t.leader, t.winner
FROM tricks t
WHERE t.game_id = $1
  AND t.round = (SELECT max(r.number) FROM rounds r WHERE r.game_id = $1)
ORDER BY t.number;

-- name: InsertPlay :exec
INSERT INTO plays (game_id, round, trick, position, seat, card)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertStandInPlay :exec
INSERT INTO stand_in_plays (game_id, round, trick, seat)
VALUES ($1, $2, $3, $4);

-- name: ListLatestRoundPlays :many
-- The cards played in the latest round stored for the game.
SELECT p.trick, p.position, p.seat, p.card
FROM plays p
WHERE p.game_id = $1
  AND p.round = (SELECT max(r.number) FROM rounds r WHERE r.game_id = $1)
ORDER BY p.trick, p.position;

-- name: InsertRoundScore :exec
INSERT INTO round_scores (game_id, round, seat, tricks_won, score)
VALUES ($1, $2, $3, $4, $5);

-- name: ListRoundScores :many
SELECT round, seat, tricks_won, score
FROM round_scores
WHERE game_id = $1
ORDER BY round, seat;

-- name: ListFinalTrickPlays :many
-- The cards of the last trick stored for the latest round that has scores,
-- with who led and who won it.
SELECT t.number, t.leader, t.winner, p.position, p.seat, p.card
FROM tricks t
JOIN plays p ON p.game_id = t.game_id AND p.round = t.round AND p.trick = t.number
WHERE t.game_id = $1
  AND t.round = (SELECT max(s.round) FROM round_scores s WHERE s.game_id = $1)
  AND t.number = (SELECT max(tl.number) FROM tricks tl WHERE tl.game_id = t.game_id AND tl.round = t.round)
ORDER BY p.position;
