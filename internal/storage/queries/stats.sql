-- name: ListPlayedSeats :many
-- Every seat of every finished game, the first game to end first, with its
-- occupant and the name of the person on it.
SELECT g.id, g.ended_at,
       s.seat, s.kind, s.user_id, s.joined, s.ai_personality, s.ai_difficulty,
       s.ai_version_major, s.ai_version_minor, s.ai_name,
       u.display_name
FROM games g
JOIN game_seats s ON s.game_id = g.id
LEFT JOIN users u ON u.id = s.user_id
WHERE g.phase = 'finished'
ORDER BY g.ended_at, g.id, s.seat;

-- name: ListPlayedRounds :many
-- Every round of every finished game. Apart from ListPlayedSeatRounds, since
-- one query for both takes over twice as long as the two.
SELECT r.game_id, r.number, r.dealer, r.trump, r.trump_seat, r.trump_stand_in
FROM games g
JOIN rounds r ON r.game_id = g.id
WHERE g.phase = 'finished'
ORDER BY r.game_id, r.number;

-- name: ListPlayedSeatRounds :many
-- What each seat bid, won and scored in every round of every finished game.
SELECT b.game_id, b.round, b.seat, b.tricks, b.stand_in, s.tricks_won, s.score
FROM games g
JOIN bids b ON b.game_id = g.id
JOIN round_scores s ON s.game_id = b.game_id AND s.round = b.round AND s.seat = b.seat
WHERE g.phase = 'finished'
ORDER BY b.game_id, b.round, b.seat;

-- name: ListStandInPlays :many
-- Each seat's round of a finished game in which a stand-in played a card. No
-- index serves it: it reads all the plays, in under a tenth of a second for
-- 2,000 games.
SELECT DISTINCT p.game_id, p.round, p.seat
FROM games g
JOIN plays p ON p.game_id = g.id
WHERE g.phase = 'finished' AND p.stand_in;
