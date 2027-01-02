//go:build integration

package storage_test

import (
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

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
// by the higher id, a game the user left part-way included, one in
// progress left out, and every page size giving the same
// games with none repeated or skipped. Each entry holds the seats at the end
// and the result the engine stated.
func TestFinishedGamesOfAUser(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	early, late, latest := day(2022, 3, 1), day(2022, 3, 2), day(2022, 3, 3)

	type made struct {
		id      storage.GameID
		totals  [engine.Seats]int
		winners []engine.Seat
		other   engine.PlayerID
		seats   [engine.Seats]engine.Occupant
	}
	finish := func(at time.Time, leave bool) made {
		other := newUser(t, tx)
		seats := [engine.Seats]engine.Occupant{engine.Human{Player: u, Joined: 1}, engine.Human{Player: other, Joined: 2}, cautious, reckless}
		if leave {
			// The user left part-way and an AI played their seat to the end.
			ai := standIn
			ai.Original = engine.Human{Player: u, Joined: 1}
			seats[0] = ai
		}
		g := storagetest.CopyFinished(t, tx, storagetest.Copy{
			Name: "test game", Host: u, Seats: seats, Created: at, Started: at, Ended: at,
		})
		checkDerived(t, tx, g.ID)
		fin, ok := g.State.(engine.Finished)
		if !ok {
			t.Fatalf("the copy is a %T, want finished", g.State)
		}
		return made{id: g.ID, totals: fin.Totals(), winners: fin.Winners(), other: other, seats: seats}
	}
	// Made out of order, so that neither the order of making nor the id
	// alone gives the order of the list.
	second := finish(late, false)
	first := finish(early, false)
	tied := finish(late, false)
	left := finish(latest, true)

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
		for seat, occupant := range m.seats {
			// The list does not carry an AI's version.
			if ai, ok := occupant.(engine.AI); ok {
				ai.Version = engine.AIVersion{}
				occupant = ai
			}
			if g.Seats[seat] != occupant {
				t.Errorf("game %d seat %d holds %+v, want %+v", g.ID, seat, g.Seats[seat], occupant)
			}
			won := slices.Contains(m.winners, engine.Seat(seat))
			if g.Scores[seat] != m.totals[seat] || g.Won[seat] != won {
				t.Errorf("game %d seat %d: score %d won %t, the engine stated %d and %t",
					g.ID, seat, g.Scores[seat], g.Won[seat], m.totals[seat], won)
			}
		}
		if g.Names[u] == "" || g.Names[m.other] == "" {
			t.Errorf("game %d names %v, want both people", g.ID, g.Names)
		}
	}
	if !got[0].Ended.Equal(latest) {
		t.Errorf("the game ended at %v, want %v", got[0].Ended, latest)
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
