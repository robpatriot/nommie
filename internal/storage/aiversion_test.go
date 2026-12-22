//go:build integration

package storage_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func seatsOfState(t *testing.T, state engine.State) [engine.Seats]engine.Occupant {
	t.Helper()
	switch s := state.(type) {
	case engine.Pregame:
		return s.Seats
	case engine.Bidding:
		return s.Seats
	case engine.TrumpSelection, engine.Playing, engine.Finished, engine.Abandoned:
	}
	t.Fatalf("no seats read from %T", state)
	return [engine.Seats]engine.Occupant{}
}

func TestAISeatsKeepTheirVersionThroughStorage(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	added := engine.AI{Personality: "cautious", Difficulty: "strong", Version: engine.AIVersion{Major: 3, Minor: 12}, Name: "Ada"}
	standing := engine.AI{Personality: "standin", Difficulty: "medium", Version: engine.AIVersion{Major: 2, Minor: 0}, Name: "Zen"}

	h, host := newTable(t, tx, seedFrom(41))
	guest := newUser(t, tx)
	h.must(guest, engine.Join{})
	h.must(host, engine.AddAI{AI: added})
	h.must(host, engine.AddAI{AI: added})

	// The pregame, loaded afresh, holds the version the AI was added with.
	loaded, err := storage.Load(t.Context(), tx, h.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	for seat := 2; seat < engine.Seats; seat++ {
		if got := seatsOfState(t, loaded.State)[seat]; got != engine.Occupant(added) {
			t.Errorf("pregame: seat %d is %+v, want %+v", seat, got, added)
		}
	}

	h.must(host, engine.SetReady{Ready: true})
	h.must(guest, engine.SetReady{Ready: true})
	h.must(host, startGame(h.g.State))
	loaded, err = storage.Load(t.Context(), tx, h.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	for seat := 2; seat < engine.Seats; seat++ {
		if got := seatsOfState(t, loaded.State)[seat]; got != engine.Occupant(added) {
			t.Errorf("started game: seat %d is %+v, want %+v", seat, got, added)
		}
	}

	h.must(guest, engine.Leave{StandIn: standing})
	loaded, err = storage.Load(t.Context(), tx, h.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	got, ok := seatsOfState(t, loaded.State)[1].(engine.AI)
	if !ok {
		t.Fatalf("seat 1 holds %T after the guest left, want an AI", seatsOfState(t, loaded.State)[1])
	}
	if got.Personality != standing.Personality || got.Difficulty != standing.Difficulty || got.Version != standing.Version || got.Original.Player != guest {
		t.Errorf("the stand-in loads as %+v, want %+v standing in for %d", got, standing, guest)
	}
}

func TestTheSchemaRefusesAnIncompleteOrOutOfRangeVersion(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedTable(t, tx, seedFrom(42), 1)
	game := int64(h.g.ID)

	// Seat 0 is the human's, seats 1 to 3 are AI players.
	refused := []struct{ name, sql string }{
		{"personality without a version", "UPDATE game_seats SET ai_version_major = NULL, ai_version_minor = NULL WHERE game_id = $1 AND seat = 1"},
		{"a version without a personality", "UPDATE game_seats SET ai_version_major = 1, ai_version_minor = 0 WHERE game_id = $1 AND seat = 0"},
		{"only the major", "UPDATE game_seats SET ai_version_minor = NULL WHERE game_id = $1 AND seat = 1"},
		{"only the minor", "UPDATE game_seats SET ai_version_major = NULL WHERE game_id = $1 AND seat = 1"},
		{"a major of 0", "UPDATE game_seats SET ai_version_major = 0 WHERE game_id = $1 AND seat = 1"},
		{"a negative major", "UPDATE game_seats SET ai_version_major = -1 WHERE game_id = $1 AND seat = 1"},
		{"a negative minor", "UPDATE game_seats SET ai_version_minor = -1 WHERE game_id = $1 AND seat = 1"},
	}
	for _, c := range refused {
		sp, err := tx.Begin(t.Context())
		if err != nil {
			t.Fatalf("savepoint: %v", err)
		}
		if _, err := sp.Exec(t.Context(), c.sql, game); err == nil {
			t.Errorf("%s: the schema accepted it", c.name)
		}
		if err := sp.Rollback(t.Context()); err != nil {
			t.Fatalf("rolling back to the savepoint: %v", err)
		}
	}

	accepted := []string{
		"UPDATE game_seats SET ai_version_major = 1, ai_version_minor = 0 WHERE game_id = $1 AND seat = 1",
		"UPDATE game_seats SET ai_version_major = 2, ai_version_minor = 10 WHERE game_id = $1 AND seat = 1",
	}
	for _, sql := range accepted {
		if _, err := tx.Exec(t.Context(), sql, game); err != nil {
			t.Errorf("%s: refused: %v", sql, err)
		}
	}
}

func TestAHumanTakingASeatBackLeavesItsRowWithoutAVersion(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, users := startedTable(t, tx, seedFrom(43), 2)
	leaver := users[1]

	h.must(leaver, engine.Leave{StandIn: standIn})
	var seat int
	err := tx.QueryRow(t.Context(),
		"SELECT seat FROM game_seats WHERE game_id = $1 AND user_id = $2", int64(h.g.ID), int64(leaver)).Scan(&seat)
	if err != nil {
		t.Fatalf("finding the stand-in's seat: %v", err)
	}
	const withVersion = "SELECT count(*) FROM game_seats WHERE game_id = $1 AND seat = $2 AND ai_version_major IS NOT NULL AND ai_version_minor IS NOT NULL"
	if n := queryInt(t, tx, withVersion, int64(h.g.ID), seat); n != 1 {
		t.Fatalf("while an AI stands in, the seat's row has no version")
	}

	h.must(leaver, engine.TakeSeatBack{})
	const anyVersion = "SELECT count(*) FROM game_seats WHERE game_id = $1 AND seat = $2 AND (ai_version_major IS NOT NULL OR ai_version_minor IS NOT NULL)"
	if n := queryInt(t, tx, anyVersion, int64(h.g.ID), seat); n != 0 {
		t.Errorf("after the human took the seat back its row holds a version")
	}
	if n := queryInt(t, tx, "SELECT count(*) FROM game_seats WHERE game_id = $1 AND seat = $2 AND kind = 'human'", int64(h.g.ID), seat); n != 1 {
		t.Errorf("the seat's row is not a human's")
	}
}
