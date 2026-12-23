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

-- Held until the transaction ends. Rows that refer to the user, such as a
-- seat in another game, can still be written meanwhile, which FOR UPDATE
-- would prevent.
-- name: LockUser :one
SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE;

-- A racing first sign-in finds the row the first one made.
-- name: InsertUserSettings :exec
INSERT INTO user_settings (user_id) VALUES ($1)
ON CONFLICT DO NOTHING;

-- An account is the user and their settings. Each write below changes one
-- column and returns the whole account, the same columns as this, so that
-- no second statement reads it back.
-- name: AccountByID :one
SELECT u.id, u.display_name, u.is_admin,
       s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
       s.pause_ms, s.pause_between_tricks, s.pause_at_round_end
FROM users u
JOIN user_settings s ON s.user_id = u.id
WHERE u.id = $1;

-- name: SetDisplayName :one
UPDATE users u SET display_name = $2
FROM user_settings s
WHERE u.id = $1 AND s.user_id = u.id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetColourScheme :one
UPDATE user_settings s SET colour_scheme = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetTheme :one
UPDATE user_settings s SET theme = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetLocale :one
UPDATE user_settings s SET locale = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetConfirmCardPlay :one
UPDATE user_settings s SET confirm_card_play = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetPauseMs :one
UPDATE user_settings s SET pause_ms = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetPauseBetweenTricks :one
UPDATE user_settings s SET pause_between_tricks = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;

-- name: SetPauseAtRoundEnd :one
UPDATE user_settings s SET pause_at_round_end = $2
FROM users u
WHERE s.user_id = $1 AND u.id = s.user_id
RETURNING u.id, u.display_name, u.is_admin,
          s.colour_scheme, s.theme, s.locale, s.confirm_card_play,
          s.pause_ms, s.pause_between_tricks, s.pause_at_round_end;
