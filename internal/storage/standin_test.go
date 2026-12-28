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
		t.Fatalf("marked moves %v, want %v", got, w)
	}
}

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

func TestAStandInsChoiceOfTrumpIsRecorded(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Four humans, so that whoever wins the bid can leave.
	g, users := newSIGame(t, tx, 102, 4)
	g.until(100, "the choice of trump", func(s engine.State) bool { _, ok := s.(engine.TrumpSelection); return ok })
	due, _ := engine.ToAct(g.g.State)
	var leaver engine.PlayerID
	for _, u := range users {
		if seatOfUser(t, g.g.State, u) == due {
			leaver = u
		}
	}
	round := roundOf(g.g.State)
	g.leave(leaver)
	requireOnly(t, g.stored())
	g.step()
	requireOnly(t, g.stored(), standInKey{"trump", round, 0, int(due)})
	g.requireRecorded()
}

// A round's row says nothing of trump until one is chosen, and then the trump,
// the seat that chose it and whether a stand-in did, all at once.
func TestWhoChoseTrumpIsUnknownUntilItIsChosen(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 107, 2)
	g.leave(users[1])
	seen := map[engine.Phase]bool{}
	for !storagetest.RoundBegun(4)(g.g.State) {
		round, phase := roundOf(g.g.State), g.g.State.Phase()
		want := 0
		if phase == engine.PhaseBidding || phase == engine.PhaseTrumpSelection {
			want = 3
		}
		if n := queryInt(t, tx, "SELECT num_nulls(trump, trump_seat, trump_stand_in) FROM rounds WHERE game_id = $1 AND number = $2",
			g.g.ID, round); n != want {
			t.Fatalf("round %d in phase %d: %d of the trump columns are null, want %d", round, phase, n, want)
		}
		seen[phase] = true
		g.step()
	}
	for _, phase := range []engine.Phase{engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying} {
		if !seen[phase] {
			t.Fatalf("setup: phase %d was not checked", phase)
		}
	}
	g.requireRecorded()
}

// A human's moves and those of an AI the host added are not marked.
func TestAGameInWhichNobodyLeavesMarksNothing(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 103, 2)
	g.until(1000, "round 4's bidding", storagetest.RoundBegun(4))
	requireOnly(t, g.stored())
	if len(g.want) != 0 {
		t.Fatalf("setup: %d moves recorded as a stand-in's", len(g.want))
	}
	g.requireRecorded()
	for _, u := range users {
		g.requireListed(u)
	}
}

func TestOnlyTheStandInsSeatIsMarked(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 104, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.leave(users[1])
	g.until(1000, "round 2's bidding", storagetest.RoundBegun(2))
	marks := g.stored()
	if len(marks) == 0 {
		t.Fatal("a stand-in played a round and nothing is marked")
	}
	for k := range marks {
		if k.Seat != int(seat) {
			t.Errorf("%+v is marked, for a seat that no stand-in held", k)
		}
	}
	g.requireRecorded()
}

func TestAReturnStopsTheMarkingAndKeepsTheMarks(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 105, 2)
	seat := seatOfUser(t, g.g.State, users[1])
	g.leave(users[1])
	g.until(1000, "the second round", func(s engine.State) bool { return roundOf(s) >= 2 })
	away := g.stored()
	if countKind(away, "bid") == 0 || countKind(away, "play") == 0 {
		t.Fatalf("setup: marks while away %v", away)
	}
	g.requireRecorded()

	g.back(users[1])
	if got := g.stored(); !maps.Equal(got, away) {
		t.Fatalf("a return changed the marks: %v, was %v", got, away)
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
		t.Fatalf("marks after the return: %v, want only those of the absence %v", got, away)
	}
	g.requireRecorded()
}

func TestEachSeatIsMarkedOnItsOwn(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 106, 3)
	a, b := seatOfUser(t, g.g.State, users[1]), seatOfUser(t, g.g.State, users[2])
	g.leave(users[1])
	g.leave(users[2])
	g.until(1000, "the second round", func(s engine.State) bool { return roundOf(s) >= 2 })
	marks := g.stored()
	for _, seat := range []engine.Seat{a, b} {
		n := 0
		for k := range marks {
			if k.Seat == int(seat) {
				n++
			}
		}
		if n == 0 {
			t.Fatalf("nothing is marked for seat %d while both were away: %v", seat, marks)
		}
	}
	for k := range marks {
		if k.Seat != int(a) && k.Seat != int(b) {
			t.Fatalf("%+v is marked, for a seat no stand-in held", k)
		}
	}
	g.requireRecorded()

	g.back(users[1])
	firstAway := map[standInKey]bool{}
	for k := range marks {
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
		} else if !marks[k] {
			grewB = true
		}
	}
	if !maps.Equal(gotA, firstAway) {
		t.Fatalf("seat %d's marks after its return: %v, want %v", a, gotA, firstAway)
	}
	if !grewB {
		t.Fatalf("seat %d, still away, gained no marks over two rounds", b)
	}
	g.requireRecorded()
}

// Leaving and returning in bidding, in trump selection and in the middle of a
// trick, over fixed seeds, in games played until round 14's bidding begins.
// The query is asked of every player both while away and once returned.
func TestTheMarksAreExactlyTheStandInMoves(t *testing.T) {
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
			listAll := func() {
				for _, u := range users {
					g.requireListed(u)
				}
			}
			next := 0
			for {
				for next < len(schedule) && schedule[next].when(g.g.State) {
					e := schedule[next]
					listAll()
					if e.leave {
						g.leave(users[e.user])
					} else {
						g.back(users[e.user])
					}
					listAll()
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
			marks := g.stored()
			for _, kind := range []string{"bid", "play", "trump"} {
				if countKind(marks, kind) == 0 {
					t.Errorf("the game has no stand-in %s", kind)
				}
			}
			g.requireRecorded()
			checkDerived(t, tx, g.g.ID)
			if n := g.requireListed(users[0]); n != 0 {
				t.Errorf("the player who never left has %d moves listed", n)
			}
			for _, u := range users[1:] {
				if g.requireListed(u) == 0 {
					t.Errorf("player %d left and has no moves listed", u)
				}
			}
			if n := queryInt(t, tx, "SELECT count(*) FROM ("+theQuery+") q", newUser(t, tx)); n != 0 {
				t.Errorf("a player in no game has %d moves listed", n)
			}
		})
	}
}

func TestTheLoaderDoesNotReadTheMarks(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	g := withAllKinds(t, tx, 120)
	before, err := storage.Load(t.Context(), tx, g.g.ID)
	if err != nil {
		t.Fatalf("loading: %v", err)
	}
	for _, change := range []string{
		"UPDATE bids SET stand_in = NOT stand_in WHERE game_id = $1",
		"UPDATE plays SET stand_in = NOT stand_in WHERE game_id = $1",
		"UPDATE rounds SET trump_stand_in = NOT trump_stand_in, trump_seat = (trump_seat + 1) % 4 WHERE game_id = $1",
	} {
		tag, err := tx.Exec(t.Context(), change, g.g.ID)
		if err != nil {
			t.Fatalf("%s: %v", change, err)
		}
		if tag.RowsAffected() == 0 {
			t.Fatalf("setup: %s changed nothing", change)
		}
	}
	after, err := storage.Load(t.Context(), tx, g.g.ID)
	if err != nil {
		t.Fatalf("loading with the marks changed: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("with the marks changed the game loads as\n%+v\nand before as\n%+v", after, before)
	}
}
