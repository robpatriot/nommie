//go:build integration

package storage_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

// Leaving and returning in bidding, in trump selection and in the middle of a
// trick, in a game played until round 14's bidding begins: the moves marked
// are exactly those a stand-in made, and not those of an AI the host added.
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
	tx := testdb.Tx(t)
	g, users := newSIGame(t, tx, 110, 3)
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
	marks := g.stored()
	for _, kind := range []string{"bid", "play", "trump"} {
		if countKind(marks, kind) == 0 {
			t.Errorf("the game has no stand-in %s", kind)
		}
	}
	g.requireRecorded()
	checkDerived(t, tx, g.g.ID)
}
