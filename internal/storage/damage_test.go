//go:build integration

package storage_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

type damage struct {
	name string
	sql  string // $1 is the game's id
}

// loadDamaged applies each damage to the game inside a savepoint and requires
// Load to return an error that is not ErrNoGame. The game must load before.
func loadDamaged(t *testing.T, h *table, damages []damage) {
	t.Helper()
	ctx := t.Context()
	if _, err := storage.Load(ctx, h.tx, h.g.ID); err != nil {
		t.Fatalf("the undamaged game does not load: %v", err)
	}
	for _, d := range damages {
		sp, err := h.tx.Begin(ctx)
		if err != nil {
			t.Fatalf("savepoint: %v", err)
		}
		if _, err := sp.Exec(ctx, d.sql, h.g.ID); err != nil {
			t.Fatalf("%s: the damage itself failed: %v", d.name, err)
		}
		got, err := storage.Load(ctx, sp, h.g.ID)
		if err == nil {
			t.Errorf("%s: Load returned a game: %+v", d.name, got.State)
		} else if errors.Is(err, storage.ErrNoGame) {
			t.Errorf("%s: Load said there is no such game: %v", d.name, err)
		}
		if err := sp.Rollback(ctx); err != nil {
			t.Fatalf("rolling back the savepoint: %v", err)
		}
	}
}

// Round 1 is scored and round 2 is being played, with two tricks complete and
// a third opened.
func TestLoadRefusesDamagedRoundInPlay(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedGameAfter(t, tx, 30, 70)
	if p, ok := h.g.State.(engine.Playing); !ok || p.Number != 2 || len(p.Tricks) != 2 || len(p.Plays) != 0 {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"a bid of a scored round is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 1 AND position = 2"},
		{"a bid of the round in play is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 2 AND position = 0"},
		{"a completed trick has no winner", "UPDATE tricks SET winner = NULL WHERE game_id = $1 AND round = 2 AND number = 1"},
		{"a completed trick is missing a card", "DELETE FROM plays WHERE game_id = $1 AND round = 2 AND trick = 1 AND position = 3"},
		{"the open trick has a winner", "UPDATE tricks SET winner = 0 WHERE game_id = $1 AND round = 2 AND number = 3"},
		{"the open trick is missing", "DELETE FROM tricks WHERE game_id = $1 AND round = 2 AND number = 3"},
		{"every trick of the round is missing", "DELETE FROM tricks WHERE game_id = $1 AND round = 2"},
		{"a trick is missing from the middle", "DELETE FROM tricks WHERE game_id = $1 AND round = 2 AND number = 1"},
		{"a score row is missing", "DELETE FROM round_scores WHERE game_id = $1 AND round = 1 AND seat = 3"},
		{"a scored round has no scores", "DELETE FROM round_scores WHERE game_id = $1 AND round = 1"},
		{"a round is missing", "DELETE FROM rounds WHERE game_id = $1 AND number = 1"},
		{"a later round has no scored round before it", "INSERT INTO rounds (game_id, number, dealer) VALUES ($1, 3, 0)"},
		{"the round in play has no trump", "UPDATE rounds SET trump = NULL WHERE game_id = $1 AND number = 2"},
		{"a scored round has no trump", "UPDATE rounds SET trump = NULL WHERE game_id = $1 AND number = 1"},
		{"the phase says bidding", "UPDATE games SET phase = 'bidding' WHERE id = $1"},
		{"the phase says trump selection", "UPDATE games SET phase = 'trump_selection' WHERE id = $1"},
		{"the phase says finished", "UPDATE games SET phase = 'finished' WHERE id = $1"},
		{"the phase says pregame", "UPDATE games SET phase = 'pregame' WHERE id = $1"},
		{"the seed is not the one the hands were dealt from", "UPDATE games SET seed = decode(repeat('ab', 32), 'hex') WHERE id = $1"},
	})
}

func TestLoadRefusesDamagedBidding(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Round 1 with three bids made.
	h, _ := startedGameAfter(t, tx, 31, 3)
	if b, ok := h.g.State.(engine.Bidding); !ok || len(b.Bids) != 3 {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"a fourth bid is stored while bidding", `INSERT INTO bids (game_id, round, position, seat, tricks)
			SELECT $1, 1, 3, s, 0 FROM generate_series(0, 3) s
			WHERE s NOT IN (SELECT seat FROM bids WHERE game_id = $1 AND round = 1)`},
		{"trump is set while bidding", "UPDATE rounds SET trump = 'hearts' WHERE game_id = $1 AND number = 1"},
		{"the round is missing", "DELETE FROM rounds WHERE game_id = $1"},
		{"the first bid is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 1 AND position = 0"},
		{"a middle bid is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 1 AND position = 1"},
		{"the phase says trump selection with three bids", "UPDATE games SET phase = 'trump_selection' WHERE id = $1"},
		{"the phase says playing with three bids", "UPDATE games SET phase = 'playing' WHERE id = $1"},
		{"the phase says finished", "UPDATE games SET phase = 'finished' WHERE id = $1"},
		{"the phase says pregame", "UPDATE games SET phase = 'pregame' WHERE id = $1"},
	})
}

func TestLoadRefusesDamagedTrumpSelection(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedGameAfter(t, tx, 32, 4)
	if _, ok := h.g.State.(engine.TrumpSelection); !ok {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"trump is set while it is to be chosen", "UPDATE rounds SET trump = 'spades' WHERE game_id = $1 AND number = 1"},
		{"a bid is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 1 AND position = 1"},
		{"the phase says bidding with four bids", "UPDATE games SET phase = 'bidding' WHERE id = $1"},
		{"the phase says playing with no trump", "UPDATE games SET phase = 'playing' WHERE id = $1"},
		{"the phase says finished", "UPDATE games SET phase = 'finished' WHERE id = $1"},
	})
}

func TestLoadRefusesDamagedFirstTrick(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Trump chosen and one card played.
	h, _ := startedGameAfter(t, tx, 33, 6)
	if p, ok := h.g.State.(engine.Playing); !ok || len(p.Plays) != 1 {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"the first trick is missing", "DELETE FROM tricks WHERE game_id = $1"},
		{"the trick has a winner after one card", "UPDATE tricks SET winner = 1 WHERE game_id = $1"},
		{"the phase says bidding", "UPDATE games SET phase = 'bidding' WHERE id = $1"},
		{"the phase says trump selection", "UPDATE games SET phase = 'trump_selection' WHERE id = $1"},
		{"the phase says finished", "UPDATE games SET phase = 'finished' WHERE id = $1"},
	})
}

func TestLoadRefusesGapsInTheOpenTrick(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Bids, trump and three cards of the first trick.
	h, _ := startedGameAfter(t, tx, 41, 8)
	if p, ok := h.g.State.(engine.Playing); !ok || len(p.Plays) != 3 {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"the first card of the open trick is missing", "DELETE FROM plays WHERE game_id = $1 AND round = 1 AND trick = 1 AND position = 0"},
		{"a middle card of the open trick is missing", "DELETE FROM plays WHERE game_id = $1 AND round = 1 AND trick = 1 AND position = 1"},
	})
}

func TestLoadRefusesDamagedFinishedGame(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedTable(t, tx, seedFrom(34), 2)
	h.play(rand.New(rand.NewPCG(34, 1)), -1)
	if h.g.State.Phase() != engine.PhaseFinished {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	loadDamaged(t, h, []damage{
		{"the last round has no scores", "DELETE FROM round_scores WHERE game_id = $1 AND round = 26"},
		{"a score row of the last round is missing", "DELETE FROM round_scores WHERE game_id = $1 AND round = 26 AND seat = 0"},
		{"a middle round has no scores", "DELETE FROM round_scores WHERE game_id = $1 AND round = 13"},
		{"a bid of a scored round is missing", "DELETE FROM bids WHERE game_id = $1 AND round = 20 AND position = 0"},
		{"a round is missing", "DELETE FROM rounds WHERE game_id = $1 AND number = 7"},
		{"the phase says playing", "UPDATE games SET phase = 'playing' WHERE id = $1"},
		{"the phase says bidding", "UPDATE games SET phase = 'bidding' WHERE id = $1"},
		{"the phase says pregame", "UPDATE games SET phase = 'pregame' WHERE id = $1"},
	})
}

func seatDeletions() []damage {
	var out []damage
	for _, seat := range []string{"0", "1", "2", "3"} {
		out = append(out, damage{
			"seat " + seat + " of a started game has no row",
			"DELETE FROM game_seats WHERE game_id = $1 AND seat = " + seat,
		})
	}
	return out
}

func TestLoadRefusesAStartedGameWithAFreeSeat(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	for name, moves := range map[string]int{"bidding": 2, "trump selection": 4, "first trick": 6, "round in play": 70} {
		t.Run(name, func(t *testing.T) {
			h, _ := startedGameAfter(t, tx, 36+moves, moves)
			loadDamaged(t, h, seatDeletions())
		})
	}
	t.Run("finished", func(t *testing.T) {
		h, _ := startedTable(t, tx, seedFrom(37), 2)
		h.play(rand.New(rand.NewPCG(37, 1)), -1)
		if h.g.State.Phase() != engine.PhaseFinished {
			t.Fatalf("setup: the game is %+v", h.g.State)
		}
		loadDamaged(t, h, seatDeletions())
	})
	t.Run("abandoned", func(t *testing.T) {
		h, users := startedGameAfter(t, tx, 38, 8)
		for _, u := range users {
			h.must(u, engine.Leave{StandIn: standIn})
		}
		loadDamaged(t, h, seatDeletions())
	})
}

func TestPregameWithAFreeSeatLoads(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(39))
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.RemoveAI{Seat: 1})
	pregame, ok := h.g.State.(engine.Pregame)
	if !ok || pregame.Seats[1] != nil {
		t.Fatalf("setup: the game is %+v", h.g.State)
	}
	got, err := storage.Load(t.Context(), tx, h.g.ID)
	if err != nil || got.State.Phase() != engine.PhasePregame {
		t.Fatalf("an unstarted game with free seats: %+v, %v", got.State, err)
	}
}

func TestLoadRefusesAPregameWithRounds(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := newTable(t, tx, seedFrom(35))
	loadDamaged(t, h, []damage{
		{"the phase says bidding with no round", "UPDATE games SET phase = 'bidding' WHERE id = $1"},
		{"the phase says playing with no round", "UPDATE games SET phase = 'playing' WHERE id = $1"},
		{"the phase says finished with no rounds", "UPDATE games SET phase = 'finished' WHERE id = $1"},
	})
}
