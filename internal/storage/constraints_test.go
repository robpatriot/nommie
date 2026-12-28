//go:build integration

package storage_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/testdb"
)

const (
	uniqueViolation  = "23505"
	checkViolation   = "23514"
	notNullViolation = "23502"
)

// refused runs a statement in a savepoint that is then rolled back, and
// returns the database's error for it.
func refused(t *testing.T, tx pgx.Tx, sql string, args ...any) *pgconn.PgError {
	t.Helper()
	ctx := t.Context()
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	defer func() {
		if err := sp.Rollback(ctx); err != nil {
			t.Fatalf("rolling back the savepoint: %v", err)
		}
	}()
	_, err = sp.Exec(ctx, sql, args...)
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("%s: %v", sql, err)
	}
	return pgErr
}

func requireRefused(t *testing.T, tx pgx.Tx, name, code, constraint, sql string, args ...any) {
	t.Helper()
	err := refused(t, tx, sql, args...)
	switch {
	case err == nil:
		t.Errorf("%s: the database accepted it", name)
	case err.Code != code:
		t.Errorf("%s: code %s (%s), want %s", name, err.Code, err.Message, code)
	case constraint != "" && err.ConstraintName != constraint:
		t.Errorf("%s: constraint %q, want %q", name, err.ConstraintName, constraint)
	}
}

func TestSeatConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(50))
	id := h.g.ID
	other := newUser(t, tx)

	requireRefused(t, tx, "one user in two seats of a game", uniqueViolation, "game_seats_game_id_user_id_key",
		`INSERT INTO game_seats (game_id, seat, kind, user_id, joined) VALUES ($1, 1, 'human', $2, 2)`, id, host)
	requireRefused(t, tx, "two occupants of one seat", uniqueViolation, "game_seats_pkey",
		`INSERT INTO game_seats (game_id, seat, kind, user_id, joined) VALUES ($1, 0, 'human', $2, 2)`, id, other)
	requireRefused(t, tx, "a seat number of 4", checkViolation, "game_seats_seat_check",
		`INSERT INTO game_seats (game_id, seat, kind, user_id, joined) VALUES ($1, 4, 'human', $2, 2)`, id, other)
	if err := refused(t, tx,
		`INSERT INTO game_seats (game_id, seat, kind, user_id, joined) VALUES ($1, 1, 'human', $2, 2)`, id, other); err != nil {
		t.Fatalf("a different user in a free seat is refused: %v", err)
	}
	// The same user may sit in a seat of another game.
	h2, _ := newTable(t, tx, seedFrom(51))
	if err := refused(t, tx,
		`INSERT INTO game_seats (game_id, seat, kind, user_id, joined) VALUES ($1, 1, 'human', $2, 2)`, h2.g.ID, host); err != nil {
		t.Fatalf("a user in two different games is refused: %v", err)
	}
}

func TestBidConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Round 1 with two bids made, so positions 2 and 3 and two seats are free.
	h, _ := startedGameAfter(t, tx, 52, 2)
	id := h.g.ID
	bidders := collect[bidRow](t, tx, "SELECT round, position, seat, tricks FROM bids WHERE game_id = $1 ORDER BY position", id)
	if len(bidders) != 2 {
		t.Fatalf("setup: %d bids", len(bidders))
	}
	var free []int
	for s := range engine.Seats {
		if s != bidders[0].Seat && s != bidders[1].Seat {
			free = append(free, s)
		}
	}
	const insert = `INSERT INTO bids (game_id, round, position, seat, tricks, stand_in) VALUES ($1, 1, $2, $3, $4, false)`

	requireRefused(t, tx, "a bid that does not say whether a stand-in made it", notNullViolation, "",
		`INSERT INTO bids (game_id, round, position, seat, tricks) VALUES ($1, 1, 2, $2, 1)`, id, free[0])
	requireRefused(t, tx, "a second bid by one seat", uniqueViolation, "bids_game_id_round_seat_key",
		insert, id, 2, bidders[0].Seat, 1)
	requireRefused(t, tx, "two bids at one position", uniqueViolation, "bids_pkey",
		insert, id, 1, free[0], 1)
	requireRefused(t, tx, "a bid of 14", checkViolation, "bids_tricks_check",
		insert, id, 2, free[0], 14)
	requireRefused(t, tx, "a bid of -1", checkViolation, "bids_tricks_check",
		insert, id, 2, free[0], -1)
	requireRefused(t, tx, "a position of 4", checkViolation, "bids_position_check",
		insert, id, 4, free[0], 1)
	requireRefused(t, tx, "a seat of 4", checkViolation, "bids_seat_check",
		insert, id, 2, 4, 1)
	requireRefused(t, tx, "a bid in a round that is not stored", "23503", "",
		`INSERT INTO bids (game_id, round, position, seat, tricks, stand_in) VALUES ($1, 2, 0, 0, 1, false)`, id)
	if err := refused(t, tx, insert, id, 2, free[0], 13); err != nil {
		t.Fatalf("a bid of 13 by a seat that has not bid is refused: %v", err)
	}
}

func TestPlayConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Round 1: trick 1 complete, trick 2 open with two cards played.
	h, _ := startedGameAfter(t, tx, 53, 11)
	id := h.g.ID
	all := collect[playRow](t, tx, "SELECT round, trick, position, seat, card FROM plays WHERE game_id = $1 ORDER BY trick, position", id)
	if len(all) != 6 {
		t.Fatalf("setup: %d plays", len(all))
	}
	var open []playRow
	var used []string
	for _, p := range all {
		used = append(used, p.Card)
		if p.Trick == 2 {
			open = append(open, p)
		}
	}
	if len(open) != 2 {
		t.Fatalf("setup: %d cards in the open trick", len(open))
	}
	var unused string
	for _, rank := range "23456789TJQKA" {
		for _, suit := range "CDHS" {
			if c := string([]rune{rank, suit}); !slices.Contains(used, c) {
				unused = c
			}
		}
	}
	var freeSeat int
	for s := range engine.Seats {
		if s != open[0].Seat && s != open[1].Seat {
			freeSeat = s
		}
	}
	const insert = `INSERT INTO plays (game_id, round, trick, position, seat, card, stand_in) VALUES ($1, 1, 2, $2, $3, $4, false)`

	requireRefused(t, tx, "a play that does not say whether a stand-in made it", notNullViolation, "",
		`INSERT INTO plays (game_id, round, trick, position, seat, card) VALUES ($1, 1, 2, 2, $2, $3)`, id, freeSeat, unused)
	requireRefused(t, tx, "a second card from one seat in a trick", uniqueViolation, "plays_game_id_round_trick_seat_key",
		insert, id, 2, open[0].Seat, unused)
	requireRefused(t, tx, "two cards at one position of a trick", uniqueViolation, "plays_pkey",
		insert, id, 0, freeSeat, unused)
	requireRefused(t, tx, "a card played twice in a round", uniqueViolation, "plays_game_id_round_card_key",
		insert, id, 2, freeSeat, all[0].Card)
	requireRefused(t, tx, "a position of 4", checkViolation, "plays_position_check",
		insert, id, 4, freeSeat, unused)
	requireRefused(t, tx, "a play in a trick that is not stored", "23503", "",
		`INSERT INTO plays (game_id, round, trick, position, seat, card, stand_in) VALUES ($1, 1, 5, 0, 0, $2, false)`, id, unused)
	if err := refused(t, tx, insert, id, 2, freeSeat, unused); err != nil {
		t.Fatalf("an unplayed card from a seat that has not played is refused: %v", err)
	}

	for _, card := range []string{"", "A", "1S", "0S", "10S", "XS", "AX", "as", "aS", "As", "ASS", " AS", "AS ", "S A", "JOKER", "1C"} {
		requireRefused(t, tx, "the card "+card, checkViolation, "plays_card_check", insert, id, 2, freeSeat, card)
	}
	for _, card := range []string{"2C", "9D", "TH", "JS", "QC", "KD", "AH"} {
		if err := refused(t, tx, insert, id, 2, freeSeat, card); err != nil && err.ConstraintName == "plays_card_check" {
			t.Errorf("the card %s is refused as malformed", card)
		}
	}
}

// A choice of trump is stored whole or not at all.
func TestTrumpColumnConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Rounds 1 and 2 are stored, so round 3 is free.
	h, _ := startedGameAfter(t, tx, 55, 70)
	id := h.g.ID
	const insert = `INSERT INTO rounds (game_id, number, dealer, trump, trump_seat, trump_stand_in)
		VALUES ($1, 3, 0, $2::trump, $3, $4)`

	for _, c := range []struct {
		name                 string
		trump, seat, standIn any
	}{
		{"a trump alone", "hearts", nil, nil},
		{"a chooser alone", nil, 1, nil},
		{"a stand-in mark alone", nil, nil, false},
		{"a trump with no chooser", "hearts", nil, false},
		{"a trump with no stand-in mark", "hearts", 1, nil},
		{"a chooser with no trump", nil, 1, true},
	} {
		requireRefused(t, tx, c.name, checkViolation, "", insert, id, c.trump, c.seat, c.standIn)
	}
	for _, seat := range []int{-1, 4} {
		requireRefused(t, tx, fmt.Sprintf("trump chosen by seat %d", seat), checkViolation, "",
			insert, id, "hearts", seat, false)
	}
	for _, seat := range []int{0, 3} {
		if err := refused(t, tx, insert, id, "hearts", seat, true); err != nil {
			t.Errorf("trump chosen by seat %d is refused: %v", seat, err)
		}
	}
	if err := refused(t, tx, insert, id, nil, nil, nil); err != nil {
		t.Errorf("a round with no trump yet is refused: %v", err)
	}
	for _, column := range []string{"trump", "trump_seat", "trump_stand_in"} {
		requireRefused(t, tx, "clearing "+column+" alone", checkViolation, "",
			"UPDATE rounds SET "+column+" = NULL WHERE game_id = $1 AND number = 1", id)
	}
}

// A stand-in's move is marked on the move, not in a table of its own.
func TestThereAreNoStandInTables(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	if n := queryInt(t, tx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'bids'`); n != 1 {
		t.Fatalf("setup: the catalogue lists %d tables of bids", n)
	}
	if n := queryInt(t, tx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND starts_with(tablename, 'stand_in_')`); n != 0 {
		t.Errorf("%d tables have a name that begins stand_in_", n)
	}
}

func TestGameConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	const insert = `INSERT INTO games (name, seed, phase) VALUES ('g', $1, 'pregame')`
	for _, n := range []int{0, 1, 31, 33, 64} {
		requireRefused(t, tx, "a seed of that many bytes", checkViolation, "games_seed_check", insert, make([]byte, n))
	}
	if err := refused(t, tx, insert, make([]byte, 32)); err != nil {
		t.Fatalf("a seed of 32 bytes is refused: %v", err)
	}
	requireRefused(t, tx, "an empty name", checkViolation, "games_name_check",
		`INSERT INTO games (name, seed, phase) VALUES ('', $1, 'pregame')`, make([]byte, 32))
}

func TestRoundAndScoreConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedGameAfter(t, tx, 54, 70)
	id := h.g.ID
	requireRefused(t, tx, "a round stored twice", uniqueViolation, "rounds_pkey",
		`INSERT INTO rounds (game_id, number, dealer) VALUES ($1, 1, 0)`, id)
	requireRefused(t, tx, "round 27", checkViolation, "rounds_number_check",
		`INSERT INTO rounds (game_id, number, dealer) VALUES ($1, 27, 0)`, id)
	requireRefused(t, tx, "round 0", checkViolation, "rounds_number_check",
		`INSERT INTO rounds (game_id, number, dealer) VALUES ($1, 0, 0)`, id)
	requireRefused(t, tx, "a dealer of 4", checkViolation, "rounds_dealer_check",
		`INSERT INTO rounds (game_id, number, dealer) VALUES ($1, 3, 4)`, id)
	requireRefused(t, tx, "a trick stored twice", uniqueViolation, "tricks_pkey",
		`INSERT INTO tricks (game_id, round, number, leader) VALUES ($1, 2, 1, 0)`, id)
	requireRefused(t, tx, "trick 14", checkViolation, "tricks_number_check",
		`INSERT INTO tricks (game_id, round, number, leader) VALUES ($1, 2, 14, 0)`, id)
	requireRefused(t, tx, "a score row stored twice", uniqueViolation, "round_scores_pkey",
		`INSERT INTO round_scores (game_id, round, seat, tricks_won, score) VALUES ($1, 1, 0, 0, 0)`, id)
	requireRefused(t, tx, "a negative score", checkViolation, "round_scores_score_check",
		`INSERT INTO round_scores (game_id, round, seat, tricks_won, score) VALUES ($1, 2, 0, 0, -1)`, id)
}
