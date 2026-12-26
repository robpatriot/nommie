-- The whole schema. Until go-live this file is edited in place and no second
-- migration is added: a database that has already applied it must be
-- recreated to pick up a change.
--
-- The game tables hold facts, and values that follow from a rule only as the
-- engine stated them once they could no longer change. Nothing here
-- works out a rule. A column that is not known yet is null, never a
-- placeholder.

-- +goose Up

CREATE TABLE users (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- The identity provider's id for the account. It is what finds a user at
    -- sign-in: it never changes, and an email can.
    subject      text        NOT NULL UNIQUE CHECK (subject <> ''),
    -- The verified email of the latest sign-in, trimmed and in lower case.
    email        text        NOT NULL CHECK (email <> ''),
    display_name text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 20),
    is_admin     boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TYPE colour_scheme AS ENUM ('system', 'light', 'dark');
CREATE TYPE theme AS ENUM ('standard', 'high_roller', 'oldtime');
CREATE TYPE locale AS ENUM ('browser', 'en-GB', 'fr-FR', 'de-DE', 'es-ES', 'it-IT');

-- A user's settings. The row is made with its user, so every user has one,
-- and the defaults of a new user's settings are these columns' defaults and
-- are written nowhere else.
CREATE TABLE user_settings (
    user_id              bigint        PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    colour_scheme        colour_scheme NOT NULL DEFAULT 'system',
    theme                theme         NOT NULL DEFAULT 'standard',
    locale               locale        NOT NULL DEFAULT 'browser',
    confirm_card_play    boolean       NOT NULL DEFAULT true,
    -- How long the page holds a finished trick or round, in milliseconds.
    pause_ms             integer       NOT NULL DEFAULT 2000 CHECK (pause_ms BETWEEN 0 AND 10000),
    pause_between_tricks boolean       NOT NULL DEFAULT true,
    pause_at_round_end   boolean       NOT NULL DEFAULT true
);

-- One row for each signed-in browser. Deleting the row ends the
-- session.
CREATE TABLE sessions (
    -- The SHA-256 of the token in the cookie. The token itself is stored
    -- nowhere, so a copy of this table signs nobody in.
    token_hash   bytea       PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    user_id      bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL,
    -- Moved on as the session is used, though not on every call. A session
    -- unused for too long has ended.
    last_seen_at timestamptz NOT NULL,
    -- The session ends here however much it is used.
    expires_at   timestamptz NOT NULL
);

CREATE INDEX sessions_user_id ON sessions (user_id);

CREATE TYPE game_phase AS ENUM (
    'pregame', 'bidding', 'trump_selection', 'playing', 'finished'
);

CREATE TYPE trump AS ENUM ('clubs', 'diamonds', 'hearts', 'spades', 'no_trumps');

CREATE TYPE occupant_kind AS ENUM ('human', 'ai');

CREATE TABLE games (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    -- The source of every deal. It never leaves the server.
    seed       bytea       NOT NULL CHECK (octet_length(seed) = 32),
    -- Null when nobody holds the host's powers.
    host_id    bigint      REFERENCES users,
    phase      game_phase  NOT NULL,
    -- Goes up by one with every committed change to the game.
    version    bigint      NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    ended_at   timestamptz,
    -- The code that opens a locked game. Null when the game is not locked.
    join_code  text        CHECK (join_code ~ '^[A-HJ-NP-Z][2-9A-HJ-NP-Z]{3}$')
);

-- One row for each person who has given a locked game's code, and for its
-- creator. It lets them open the game without a seat in it, and says nothing
-- of whether they are watching.
CREATE TABLE game_entries (
    game_id bigint NOT NULL REFERENCES games ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users,
    PRIMARY KEY (game_id, user_id)
);

-- One row for each occupied seat; a free seat has none. The seat is the
-- stable thing and its occupant changes.
CREATE TABLE game_seats (
    game_id        bigint        NOT NULL REFERENCES games ON DELETE CASCADE,
    seat           smallint      NOT NULL CHECK (seat BETWEEN 0 AND 3),
    kind           occupant_kind NOT NULL,
    -- The human in the seat. On an AI's row it is the human whose seat this
    -- is, for whom the AI is playing since they left; it is null for
    -- an AI the host added.
    user_id        bigint        REFERENCES users,
    -- That human's place in the order the game's humans sat down.
    joined         integer       CHECK (joined >= 1),
    -- Labels the AI package owns; null on a human's row.
    ai_personality text,
    ai_difficulty  text,
    -- The version of the AI's personality that the seat was stamped with,
    -- as major.minor. Read as stored: nothing checks it against the code.
    ai_version_major smallint CHECK (ai_version_major >= 1),
    ai_version_minor smallint CHECK (ai_version_minor >= 0),
    -- The seat's name, drawn when the AI took the seat and kept until it
    -- leaves it.
    ai_name        text          CHECK (ai_name <> ''),
    ready          boolean       NOT NULL DEFAULT false,
    -- Since when the game has been waiting for this seat's human to move.
    -- Null when it is not waiting on them. Who a game waits on is the
    -- engine's statement, written with every change.
    waiting_since  timestamptz,
    PRIMARY KEY (game_id, seat),
    -- Nobody holds two seats in one game.
    UNIQUE (game_id, user_id),
    CHECK ((user_id IS NULL) = (joined IS NULL)),
    CHECK ((ai_personality IS NULL) = (ai_difficulty IS NULL)),
    CHECK ((ai_personality IS NULL) = (ai_version_major IS NULL)),
    CHECK ((ai_personality IS NULL) = (ai_version_minor IS NULL)),
    CHECK ((kind = 'ai') = (ai_personality IS NOT NULL)),
    CHECK ((kind = 'ai') = (ai_name IS NOT NULL)),
    CHECK (kind = 'ai' OR user_id IS NOT NULL),
    CHECK (waiting_since IS NULL OR kind = 'human')
);

-- Finds the games waiting on one user without reading their other seats.
CREATE INDEX game_seats_waiting ON game_seats (user_id) WHERE waiting_since IS NOT NULL;

-- Finds every game one user holds a seat in, for the list of their finished
-- games.
CREATE INDEX game_seats_user ON game_seats (user_id);

CREATE TABLE rounds (
    game_id    bigint      NOT NULL REFERENCES games ON DELETE CASCADE,
    number     smallint    NOT NULL CHECK (number BETWEEN 1 AND 26),
    dealer     smallint    NOT NULL CHECK (dealer BETWEEN 0 AND 3),
    -- Null until the winning bidder has chosen.
    trump      trump,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (game_id, number)
);

CREATE TABLE bids (
    game_id    bigint      NOT NULL,
    round      smallint    NOT NULL,
    -- The order of bidding within the round, from 0.
    position   smallint    NOT NULL CHECK (position BETWEEN 0 AND 3),
    seat       smallint    NOT NULL CHECK (seat BETWEEN 0 AND 3),
    tricks     smallint    NOT NULL CHECK (tricks BETWEEN 0 AND 13),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (game_id, round, position),
    UNIQUE (game_id, round, seat),
    FOREIGN KEY (game_id, round) REFERENCES rounds ON DELETE CASCADE
);

CREATE TABLE tricks (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    number  smallint NOT NULL CHECK (number BETWEEN 1 AND 13),
    leader  smallint NOT NULL CHECK (leader BETWEEN 0 AND 3),
    -- Null until the trick's fourth card has been played.
    winner  smallint CHECK (winner BETWEEN 0 AND 3),
    PRIMARY KEY (game_id, round, number),
    FOREIGN KEY (game_id, round) REFERENCES rounds ON DELETE CASCADE
);

CREATE TABLE plays (
    game_id    bigint      NOT NULL,
    round      smallint    NOT NULL,
    trick      smallint    NOT NULL,
    -- The order of play within the trick, from 0.
    position   smallint    NOT NULL CHECK (position BETWEEN 0 AND 3),
    seat       smallint    NOT NULL CHECK (seat BETWEEN 0 AND 3),
    -- The engine's text form of a card, such as QS.
    card       text        NOT NULL CHECK (card ~ '^[2-9TJQKA][CDHS]$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (game_id, round, trick, position),
    UNIQUE (game_id, round, trick, seat),
    -- A card is played once in a round.
    UNIQUE (game_id, round, card),
    FOREIGN KEY (game_id, round, trick) REFERENCES tricks ON DELETE CASCADE
);

-- A move an AI made for a human who had left the game and kept their
-- seat. A row is written with the move and never changed: a human's move
-- has none, and nor has a move of an AI the host added. The human is the
-- one on the seat's row. Nothing here is read to load a game.
CREATE TABLE stand_in_bids (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    seat    smallint NOT NULL,
    PRIMARY KEY (game_id, round, seat),
    FOREIGN KEY (game_id, round, seat)
        REFERENCES bids (game_id, round, seat) ON DELETE CASCADE
);

CREATE TABLE stand_in_plays (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    trick   smallint NOT NULL,
    seat    smallint NOT NULL,
    PRIMARY KEY (game_id, round, trick, seat),
    FOREIGN KEY (game_id, round, trick, seat)
        REFERENCES plays (game_id, round, trick, seat) ON DELETE CASCADE
);

-- The seat is the one the engine states chose the trump.
CREATE TABLE stand_in_trumps (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    seat    smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
    PRIMARY KEY (game_id, round),
    FOREIGN KEY (game_id, round)
        REFERENCES rounds (game_id, number) ON DELETE CASCADE
);

-- Written when a round ends. Each value can be recomputed from the bids and
-- the plays, and a test checks that it matches.
CREATE TABLE round_scores (
    game_id    bigint   NOT NULL,
    round      smallint NOT NULL,
    seat       smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
    tricks_won smallint NOT NULL CHECK (tricks_won BETWEEN 0 AND 13),
    score      smallint NOT NULL CHECK (score >= 0),
    PRIMARY KEY (game_id, round, seat),
    FOREIGN KEY (game_id, round) REFERENCES rounds ON DELETE CASCADE
);

-- A finished game's result, four rows written when it finishes, as the
-- engine states it. The loader does not read them: the engine works the
-- totals out from the round scores. They are kept for the lists of finished
-- games, and a test checks that they match a replay.
CREATE TABLE game_results (
    game_id bigint   NOT NULL REFERENCES games ON DELETE CASCADE,
    seat    smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
    score   smallint NOT NULL CHECK (score >= 0),
    -- Whether the seat won. Seats tied on the highest score all won.
    won     boolean  NOT NULL,
    PRIMARY KEY (game_id, seat)
);

CREATE TYPE admin_action AS ENUM ('bootstrap_admin', 'grant_admin', 'revoke_admin', 'delete_game');

-- The audit log: one row for each change the admin role made, written in the
-- transaction of the change. A request that changed nothing or was refused
-- has none. A deleted game keeps its id, name and phase here, with no
-- reference: the game is gone.
CREATE TABLE admin_audit (
    id             bigint       GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at             timestamptz  NOT NULL,
    action         admin_action NOT NULL,
    actor_id       bigint       REFERENCES users,
    target_user_id bigint       REFERENCES users,
    game_id        bigint,
    game_name      text,
    game_phase     game_phase,
    -- Each action has exactly its own columns.
    CHECK (action <> 'bootstrap_admin'
           OR (actor_id IS NULL AND target_user_id IS NOT NULL
               AND game_id IS NULL AND game_name IS NULL AND game_phase IS NULL)),
    CHECK (action NOT IN ('grant_admin', 'revoke_admin')
           OR (actor_id IS NOT NULL AND target_user_id IS NOT NULL
               AND game_id IS NULL AND game_name IS NULL AND game_phase IS NULL)),
    CHECK (action <> 'delete_game'
           OR (actor_id IS NOT NULL AND target_user_id IS NULL
               AND game_id IS NOT NULL AND game_name IS NOT NULL AND game_phase IS NOT NULL))
);

-- Who started a deploy: a person, or the poller.
CREATE TYPE deploy_starter AS ENUM ('manual', 'automatic');

-- The report of the environment's last deploy, written by the deploy as it
-- ends (deploy/scripts/deploy), through psql in Postgres's container. One row
-- at most: each deploy replaces it. status is deploy/scripts/status's output
-- as printed.
CREATE TABLE deploy_report (
    only_row    boolean        PRIMARY KEY DEFAULT true CHECK (only_row),
    finished_at timestamptz    NOT NULL DEFAULT now(),
    started_by  deploy_starter NOT NULL,
    exit_code   integer        NOT NULL CHECK (exit_code BETWEEN 0 AND 255),
    tag         text           NOT NULL,
    version     text           NOT NULL,
    status      text           NOT NULL
);

-- Which versions the schema here serves: the record of the newest build, by
-- its commit's time, whose migration ran on this database. One row at most.
-- A deploy reads it before it migrates (deploy/scripts/serves), and only the
-- migration step writes it. Times are a commit's committer time, in seconds
-- since 1970, as the images' labels hold them.
CREATE TABLE schema_record (
    only_row      boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    tag           text        NOT NULL,
    commit_time   bigint      NOT NULL,
    -- A backend whose commit is as old as the boundary, or newer, is served.
    boundary_time bigint      NOT NULL CHECK (boundary_time BETWEEN 0 AND commit_time),
    boundary_name text        NOT NULL,
    reason        text        NOT NULL CHECK (reason IN ('first-migration', 'removal', 'limit', 'history')),
    tags_as_held  boolean     NOT NULL,
    written_at    timestamptz NOT NULL DEFAULT now()
);

-- +goose Down

DROP TABLE schema_record, deploy_report, admin_audit, game_results, round_scores, stand_in_trumps, stand_in_plays, stand_in_bids, plays, tricks, bids, rounds, game_seats, game_entries, games, sessions, user_settings, users;
DROP TYPE deploy_starter, admin_action, occupant_kind, trump, game_phase, locale, theme, colour_scheme;
