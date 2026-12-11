//go:build integration

package storage_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// finishAt plays the game to its end, each move the first the engine offers
// the seat to act, all saved at the instant. The game is loaded once, at the
// end, and not between the moves: a whole game is long. It returns the
// event that finished the game.
func (h *table) finishAt(at time.Time) engine.GameFinished {
	ctx := h.t.Context()
	var finished *engine.GameFinished
	g := h.g
	for g.State.Phase() != engine.PhaseFinished {
		seat, ok := engine.ToAct(g.State)
		if !ok {
			h.t.Fatalf("no move is due in a %T", g.State)
		}
		after, events, err := engine.Apply(g.State, seat, engine.LegalActions(g.State)[0])
		if err != nil {
			h.t.Fatalf("seat %d: %v", seat, err)
		}
		for _, e := range events {
			if e, ok := e.(engine.GameFinished); ok {
				finished = &e
			}
		}
		if g, err = storage.Save(ctx, h.tx, g, after, events, at); err != nil {
			h.t.Fatalf("saving: %v", err)
		}
	}
	loaded, err := storage.Load(ctx, h.tx, g.ID)
	if err != nil {
		h.t.Fatalf("loading the finished game: %v", err)
	}
	h.g = loaded
	if finished == nil {
		h.t.Fatalf("the game finished with no GameFinished event")
	}
	return *finished
}

func finishedGames(t tb, tx storage.Conn, u engine.PlayerID, after *storage.FinishedAfter, limit int) []storage.FinishedGame {
	got, err := storage.FinishedGames(t.Context(), tx, u, after, limit)
	if err != nil {
		t.Fatalf("listing the finished games of %d: %v", u, err)
	}
	return got
}

func finishedIDs(games []storage.FinishedGame) []storage.GameID {
	ids := make([]storage.GameID, len(games))
	for i, g := range games {
		ids[i] = g.ID
	}
	return ids
}

// The list of a user's finished games: newest first, ties on the end broken
// by the higher id, a game the user left part-way included, an abandoned
// game and one in progress left out, and every page size giving the same
// games with none repeated or skipped. Each entry holds the seats at the end
// and the result the engine stated.
func TestFinishedGamesOfAUser(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	early, late, latest := day(2022, 3, 1), day(2022, 3, 2), day(2022, 3, 3)

	type made struct {
		id       storage.GameID
		finished engine.GameFinished
		other    engine.PlayerID
	}
	finish := func(seed int, at time.Time, leave bool) made {
		h, users := startedHostedBy(t, tx, seedFrom(seed), u, 2, at)
		if leave {
			// A few moves in, the user leaves and an AI plays their seat to
			// the end.
			h.playAt(at, rand.New(rand.NewPCG(uint64(seed), 1)), 9)
			h.mustAt(at, u, engine.Leave{StandIn: standIn})
		}
		finished := h.finishAt(at)
		checkDerived(t, tx, h.g.ID)
		return made{id: h.g.ID, finished: finished, other: users[1]}
	}
	// Made out of order, so that neither the order of making nor the id
	// alone gives the order of the list.
	second := finish(701, late, false)
	first := finish(702, early, false)
	tied := finish(703, late, false)
	left := finish(704, latest, true)

	abandoned, users := startedHostedBy(t, tx, seedFrom(705), u, 2, latest)
	for _, p := range users {
		abandoned.mustAt(latest, p, engine.Leave{StandIn: standIn})
	}
	startedHostedBy(t, tx, seedFrom(706), u, 2, latest)

	// The two that ended together go by id, the higher first.
	want := []storage.GameID{left.id, tied.id, second.id, first.id}
	got := finishedGames(t, tx, u, nil, 50)
	if !slices.Equal(finishedIDs(got), want) {
		t.Fatalf("the finished games are %v, want %v", finishedIDs(got), want)
	}

	for _, m := range []made{second, first, tied, left} {
		g := got[slices.Index(want, m.id)]
		if g.Name != "test game" {
			t.Errorf("game %d is named %q", g.ID, g.Name)
		}
		for seat := range engine.Seats {
			won := slices.Contains(m.finished.Winners, engine.Seat(seat))
			if g.Scores[seat] != m.finished.Totals[seat] || g.Won[seat] != won {
				t.Errorf("game %d seat %d: score %d won %t, the engine stated %d and %t",
					g.ID, seat, g.Scores[seat], g.Won[seat], m.finished.Totals[seat], won)
			}
		}
		if g.Names[u] == "" || g.Names[m.other] == "" {
			t.Errorf("game %d names %v, want both people", g.ID, g.Names)
		}
	}
	// The user left their seat in this one: an AI played it for them to the
	// end.
	g := got[0]
	if ai, ok := g.Seats[0].(engine.AI); !ok || ai.Original.Player != u {
		t.Errorf("the seat the user left holds %+v, want an AI playing for them", g.Seats[0])
	}
	if h, ok := g.Seats[1].(engine.Human); !ok || h.Player != left.other {
		t.Errorf("the second seat holds %+v, want the other person", g.Seats[1])
	}
	if want := latest; !g.Ended.Equal(want) {
		t.Errorf("the game ended at %v, want %v", g.Ended, want)
	}

	// Each page continues after the last game of the one before.
	for size := 1; size <= len(want)+1; size++ {
		var all []storage.GameID
		var after *storage.FinishedAfter
		for pages := 0; ; pages++ {
			if pages > len(want) {
				t.Fatalf("pages of %d do not come to an end: %v", size, all)
			}
			page := finishedGames(t, tx, u, after, size)
			if len(page) > size {
				t.Fatalf("a page of %d holds %d games", size, len(page))
			}
			all = append(all, finishedIDs(page)...)
			if len(page) < size {
				break
			}
			last := page[len(page)-1]
			after = &storage.FinishedAfter{Ended: last.Ended, ID: last.ID}
		}
		if !slices.Equal(all, want) {
			t.Errorf("pages of %d give %v, want %v", size, all, want)
		}
	}

	// The other people see their own games, and someone with no seat in any
	// of them, who may have watched them all, sees none.
	if got := finishedIDs(finishedGames(t, tx, left.other, nil, 50)); !slices.Equal(got, []storage.GameID{left.id}) {
		t.Errorf("the other person in the game left part-way lists %v", got)
	}
	if got := finishedGames(t, tx, newUser(t, tx), nil, 50); len(got) != 0 {
		t.Errorf("someone with no seat lists %v", finishedIDs(got))
	}
}
