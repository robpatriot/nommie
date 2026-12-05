-- name: InsertRound :exec
INSERT INTO rounds (game_id, number, dealer)
VALUES ($1, $2, $3);

-- name: SetTrump :execrows
UPDATE rounds
SET trump = $3
WHERE game_id = $1 AND number = $2 AND trump IS NULL;

-- name: ListRounds :many
SELECT number, dealer, trump
FROM rounds
WHERE game_id = $1
ORDER BY number;

-- name: InsertBid :exec
INSERT INTO bids (game_id, round, position, seat, tricks)
VALUES ($1, $2, $3, $4, $5);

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

-- name: ListTricks :many
SELECT number, leader, winner
FROM tricks
WHERE game_id = $1 AND round = $2
ORDER BY number;

-- name: InsertPlay :exec
INSERT INTO plays (game_id, round, trick, position, seat, card)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListPlays :many
SELECT trick, position, seat, card
FROM plays
WHERE game_id = $1 AND round = $2
ORDER BY trick, position;

-- name: InsertRoundScore :exec
INSERT INTO round_scores (game_id, round, seat, tricks_won, score)
VALUES ($1, $2, $3, $4, $5);

-- name: ListRoundScores :many
SELECT round, seat, tricks_won, score
FROM round_scores
WHERE game_id = $1
ORDER BY round, seat;
