//go:build integration

package storage_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

func requireOnly(t *testing.T, got map[standInKey]bool, want ...standInKey) {
	t.Helper()
	w := map[standInKey]bool{}
	for _, k := range want {
		w[k] = true
	}
	if !maps.Equal(got, w) {
		t.Fatalf("stand-in rows %v, want %v", got, w)
	}
}

// Criterion 1.
func TestAStandInsBidIsRecorded(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 100, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.leave(users[1])
	g.until(100, "the stand-in to be due to bid", func(s engine.State) bool {
		next, ok := engine.ToAct(s)
		_, bidding := s.(engine.Bidding)
		return ok && bidding && next == seat
	})
	requireOnly(t, g.stored())
	g.step()
	requireOnly(t, g.stored(), standInKey{"bid", 1, 0, int(seat)})
}

// Criterion 2.
func TestAStandInsCardIsRecorded(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 101, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.until(100, "the play of cards", func(s engine.State) bool { _, ok := s.(engine.Playing); return ok })
	g.leave(users[1])
	g.until(100, "the stand-in to be due to play", func(s engine.State) bool {
		next, ok := engine.ToAct(s)
		return ok && next == seat
	})
	state := g.g.State.(engine.Playing)
	g.step()
	requireOnly(t, g.stored(), standInKey{"play", state.Number, len(state.Tricks) + 1, int(seat)})
}

// Criterion 3.
func TestAStandInsChoiceOfTrumpIsRecorded(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Four humans, so that whoever wins the bid can leave.
	g, users := newSIGame(t, tx, 102, 4)
	g.until(100, "the choice of trump", func(s engine.State) bool { _, ok := s.(engine.TrumpSelection); return ok })
	chooser, _ := engine.ToAct(g.g.State)
	var leaver engine.PlayerID
	for _, u := range users {
		if seatOfUser(t, g.g.State, u) == chooser {
			leaver = u
		}
	}
	round := roundOf(g.g.State)
	g.leave(leaver)
	requireOnly(t, g.stored())
	g.step()
	requireOnly(t, g.stored(), standInKey{"trump", round, 0, int(chooser)})
}

// Criterion 4: a human's moves and those of an AI the host added add nothing.
func TestAGameInWhichNobodyLeavesHasNoStandInRows(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, _ := newSIGame(t, tx, 103, 2)
	g.until(1000, "round 2's bidding", storagetest.RoundBegun(2))
	requireOnly(t, g.stored())
	if len(g.want) != 0 {
		t.Fatalf("setup: %d moves recorded as a stand-in's", len(g.want))
	}
}

// Criterion 4: with a stand-in at the table, only its seat has rows.
func TestOnlyTheStandInsSeatHasRows(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 104, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.leave(users[1])
	g.until(1000, "round 2's bidding", storagetest.RoundBegun(2))
	rows := g.stored()
	if len(rows) == 0 {
		t.Fatal("a stand-in played a round and left no rows")
	}
	for k := range rows {
		if k.Seat != int(seat) {
			t.Errorf("row %+v is for a seat that no stand-in held", k)
		}
	}
	g.requireRecorded()
}

// Criterion 5.
func TestAReturnStopsTheRecordingAndKeepsTheRows(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 105, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.leave(users[1])
	g.until(1000, "the second round", func(s engine.State) bool { return roundOf(s) >= 2 })
	away := g.stored()
	if countKind(away, "bid") == 0 || countKind(away, "play") == 0 {
		t.Fatalf("setup: rows while away %v", away)
	}
	g.requireRecorded()

	g.back(users[1])
	if got := g.stored(); !maps.Equal(got, away) {
		t.Fatalf("a return changed the rows: %v, was %v", got, away)
	}
	// The returned human moves once.
	for {
		if next, _ := engine.ToAct(g.g.State); next == seat {
			g.step()
			break
		}
		g.step()
	}
	if got := g.stored(); !maps.Equal(got, away) {
		t.Fatalf("rows after the return: %v, want only those of the absence %v", got, away)
	}
}

// Criterion 6.
func TestEachSeatIsRecordedOnItsOwn(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 106, 3)
	a, b := seatOfUser(t, g.g.State, users[1]), seatOfUser(t, g.g.State, users[2])
	g.leave(users[1])
	g.leave(users[2])
	g.until(1000, "the second round", func(s engine.State) bool { return roundOf(s) >= 2 })
	rows := g.stored()
	for _, seat := range []engine.Seat{a, b} {
		n := 0
		for k := range rows {
			if k.Seat == int(seat) {
				n++
			}
		}
		if n == 0 {
			t.Fatalf("no rows for seat %d while both were away: %v", seat, rows)
		}
	}
	for k := range rows {
		if k.Seat != int(a) && k.Seat != int(b) {
			t.Fatalf("row %+v is for a seat no stand-in held", k)
		}
	}
	g.requireRecorded()

	g.back(users[1])
	firstAway := map[standInKey]bool{}
	for k := range rows {
		if k.Seat == int(a) {
			firstAway[k] = true
		}
	}
	g.until(2000, "the fourth round", func(s engine.State) bool { return roundOf(s) >= 4 })
	after := g.stored()
	gotA := map[standInKey]bool{}
	grewB := false
	for k := range after {
		if k.Seat == int(a) {
			gotA[k] = true
		} else if !rows[k] {
			grewB = true
		}
	}
	if !maps.Equal(gotA, firstAway) {
		t.Fatalf("seat %d's rows after its return: %v, want %v", a, gotA, firstAway)
	}
	if !grewB {
		t.Fatalf("seat %d, still away, gained no rows over two rounds", b)
	}
	g.requireRecorded()
}

// Criterion 7: leaving and returning in bidding, in trump selection and in
// the middle of a trick, over fixed seeds, in games played until round 14's
// bidding begins.
func TestTheRowsAreExactlyTheStandInMoves(t *testing.T) {
	t.Parallel()
	type event struct {
		when  func(engine.State) bool
		user  int
		leave bool
	}
	inBidding := func(round, bids int) func(engine.State) bool {
		return func(s engine.State) bool {
			b, ok := s.(engine.Bidding)
			return ok && b.Number >= round && len(b.Bids) == bids
		}
	}
	inTrumps := func(round int) func(engine.State) bool {
		return func(s engine.State) bool {
			b, ok := s.(engine.TrumpSelection)
			return ok && b.Number >= round
		}
	}
	inTrick := func(round, cards int) func(engine.State) bool {
		return func(s engine.State) bool {
			b, ok := s.(engine.Playing)
			return ok && b.Number >= round && len(b.Plays) == cards
		}
	}
	schedule := []event{
		{inBidding(1, 1), 1, true},
		{inTrumps(2), 2, true},
		{inTrick(3, 2), 1, false},
		{inTrick(5, 1), 1, true},
		{inBidding(7, 2), 2, false},
		{inTrick(9, 3), 2, true},
		{inTrumps(11), 1, false},
		{inBidding(13, 0), 2, false},
	}
	for _, n := range []int{110, 111, 112} {
		t.Run(fmt.Sprint("seed ", n), func(t *testing.T) {
			t.Parallel()
			tx := testdb.Tx(t)
			g, users := newSIGame(t, tx, n, 3)
			next := 0
			for {
				for next < len(schedule) && schedule[next].when(g.g.State) {
					e := schedule[next]
					if e.leave {
						g.leave(users[e.user])
					} else {
						g.back(users[e.user])
					}
					next++
				}
				// The schedule's last event is in round 13; a seed that has
				// not met every event by round 14 never will.
				if storagetest.RoundBegun(14)(g.g.State) {
					break
				}
				g.step()
			}
			if next != len(schedule) {
				t.Fatalf("only %d of %d leaves and returns happened", next, len(schedule))
			}
			rows := g.stored()
			for _, kind := range []string{"bid", "play", "trump"} {
				if countKind(rows, kind) == 0 {
					t.Errorf("the game has no stand-in %s", kind)
				}
			}
			g.requireRecorded()
		})
	}
}

// Criterion 8.
func TestTheLoaderDoesNotReadStandInRows(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g := withAllKinds(t, tx, 120)
	with, err := storage.Load(t.Context(), tx, g.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	for _, table := range []string{"stand_in_bids", "stand_in_plays", "stand_in_trumps"} {
		if _, err := tx.Exec(t.Context(), "DELETE FROM "+table+" WHERE game_id = $1", g.g.ID); err != nil {
			t.Fatalf("deleting from %s: %v", table, err)
		}
	}
	if left := g.stored(); len(left) != 0 {
		t.Fatalf("setup: rows remain: %v", left)
	}
	without, err := storage.Load(t.Context(), tx, g.g.ID)
	if err != nil {
		t.Fatalf("loading without the rows: %v", err)
	}
	if !reflect.DeepEqual(with, without) {
		t.Fatalf("the game loads as\n%+v\nwithout its stand-in rows, and as\n%+v\nwith them", without, with)
	}
}

// Criterion 10.
func TestDeletingAGameDeletesItsStandInRows(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	doomed := withAllKinds(t, tx, 130)
	kept := withAllKinds(t, tx, 131)
	keptRows := kept.stored()

	if err := storage.DeleteGame(t.Context(), tx, doomed.g.ID); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	for _, table := range []string{"stand_in_bids", "stand_in_plays", "stand_in_trumps"} {
		if n := queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", doomed.g.ID); n != 0 {
			t.Errorf("%d rows remain in %s", n, table)
		}
	}
	if got := kept.stored(); !maps.Equal(got, keptRows) {
		t.Fatalf("the other game's rows are %v, were %v", got, keptRows)
	}
}
