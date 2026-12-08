package engine_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of the RoundStarted and TrickStarted events. The expected values come
// from the specification of those events, not from the engine.

func seCount[E engine.Event](events []engine.Event) int {
	n := 0
	for _, e := range events {
		if _, ok := e.(E); ok {
			n++
		}
	}
	return n
}

func seLast(events []engine.Event) engine.Event {
	if len(events) == 0 {
		return nil
	}
	return events[len(events)-1]
}

func seSeed() engine.Seed { return engine.Seed{3, 1, 4, 1, 5, 9, 2, 6} }

func seStart(t lsT) (engine.Bidding, []engine.Event) {
	t.Helper()
	b, events, err := engine.StartWithoutPregame(seSeed(), aiSeats)
	if err != nil {
		t.Fatalf("StartWithoutPregame: %v", err)
	}
	return b, events
}

// seApply applies an action by the seat to act, which must be accepted.
func seApply(t lsT, s engine.State, a engine.Action) (engine.State, []engine.Event) {
	t.Helper()
	seat, ok := engine.ToAct(s)
	if !ok {
		t.Fatalf("nobody to act in %T", s)
	}
	next, events, err := engine.Apply(s, seat, a)
	if err != nil {
		t.Fatalf("seat %d, %#v: %v", seat, a, err)
	}
	return next, events
}

// seToTrump bids 0 for the first three seats and a legal bid for the dealer,
// using the first legal bid each time, and returns the trump selection.
func seToTrump(t lsT, s engine.State) engine.TrumpSelection {
	t.Helper()
	for range engine.Seats {
		s, _ = seApply(t, s, engine.LegalActions(s)[0])
	}
	ts, ok := s.(engine.TrumpSelection)
	if !ok {
		t.Fatalf("after four bids state is %T, want TrumpSelection", s)
	}
	return ts
}

func TestStartedEventsStartGame(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3, 4)
	for p := engine.PlayerID(1); p <= 4; p++ {
		l, _ = lsDo(t, l, p, engine.SetReady{Ready: true})
	}
	state, events, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	want := []engine.Event{
		engine.GameStarted{},
		engine.RoundStarted{Number: 1, Dealer: engine.FirstDealer(l.Seed)},
	}
	if !slices.Equal(events, want) {
		t.Errorf("events = %#v, want %#v", events, want)
	}
	if b, ok := state.(engine.Bidding); !ok || b.Number != 1 || b.Dealer != engine.FirstDealer(l.Seed) {
		t.Errorf("state = %#v, want round 1 Bidding with the first dealer", state)
	}
}

func TestStartedEventsStartWithoutPregame(t *testing.T) {
	t.Parallel()
	seed := seSeed()
	b, events := seStart(t)
	want := []engine.Event{engine.RoundStarted{Number: 1, Dealer: engine.FirstDealer(seed)}}
	if !slices.Equal(events, want) {
		t.Errorf("events = %#v, want %#v", events, want)
	}
	if b.Number != 1 || b.Dealer != engine.FirstDealer(seed) {
		t.Errorf("state round %d dealer %d, want round 1 dealer %d", b.Number, b.Dealer, engine.FirstDealer(seed))
	}
}

func TestStartedEventsStartWithoutPregameFreeSeat(t *testing.T) {
	t.Parallel()
	for free := range engine.Seats {
		seats := aiSeats
		seats[free] = nil
		_, events, err := engine.StartWithoutPregame(seSeed(), seats)
		if err == nil {
			t.Errorf("free seat %d: no error", free)
		}
		if len(events) != 0 {
			t.Errorf("free seat %d: events = %#v, want none", free, events)
		}
	}
}

func TestStartedEventsChooseTrump(t *testing.T) {
	t.Parallel()
	b, _ := seStart(t)
	ts := seToTrump(t, b)
	chooser, _ := engine.ToAct(ts)
	state, events := seApply(t, ts, engine.ChooseTrump{Trump: engine.TrumpHearts})
	want := []engine.Event{
		engine.TrumpChosen{Seat: chooser, Trump: engine.TrumpHearts},
		engine.TrickStarted{Leader: b.Dealer.Next()},
	}
	if !slices.Equal(events, want) {
		t.Errorf("events = %#v, want %#v", events, want)
	}
	if seat, _ := engine.ToAct(state); seat != b.Dealer.Next() {
		t.Errorf("seat to act = %d, want %d", seat, b.Dealer.Next())
	}
}

func TestStartedEventsBidsCarryNeither(t *testing.T) {
	t.Parallel()
	var s engine.State
	s, _ = seStart(t)
	for range engine.Seats {
		var events []engine.Event
		s, events = seApply(t, s, engine.LegalActions(s)[0])
		if seCount[engine.RoundStarted](events)+seCount[engine.TrickStarted](events) != 0 {
			t.Errorf("a bid gave events %#v", events)
		}
	}
}

func TestStartedEventsCardWithinTrick(t *testing.T) {
	t.Parallel()
	b, _ := seStart(t)
	var s engine.State = seToTrump(t, b)
	s, _ = seApply(t, s, engine.ChooseTrump{Trump: engine.NoTrumps})
	for k := range engine.Seats - 1 {
		var events []engine.Event
		s, events = seApply(t, s, engine.LegalActions(s)[0])
		if seCount[engine.RoundStarted](events)+seCount[engine.TrickStarted](events) != 0 {
			t.Errorf("card %d of a trick gave events %#v", k+1, events)
		}
	}
}

func TestStartedEventsTrickCompleted(t *testing.T) {
	t.Parallel()
	b, _ := seStart(t)
	var s engine.State = seToTrump(t, b)
	s, _ = seApply(t, s, engine.ChooseTrump{Trump: engine.NoTrumps})
	var events []engine.Event
	for range engine.Seats {
		s, events = seApply(t, s, engine.LegalActions(s)[0])
	}
	// Round 1 has 13 tricks, so more remain to be played.
	if len(events) < 2 {
		t.Fatalf("events = %#v, want a TrickWon then a TrickStarted", events)
	}
	won, ok := events[len(events)-2].(engine.TrickWon)
	if !ok {
		t.Fatalf("second to last event is %#v, want TrickWon", events[len(events)-2])
	}
	want := engine.TrickStarted{Leader: won.Trick.Winner}
	if got := seLast(events); got != engine.Event(want) {
		t.Errorf("last event = %#v, want %#v", got, want)
	}
	if seat, _ := engine.ToAct(s); seat != won.Trick.Winner {
		t.Errorf("seat to act = %d, want the trick winner %d", seat, won.Trick.Winner)
	}
}

func TestStartedEventsRoundCompleted(t *testing.T) {
	t.Parallel()
	b, _ := seStart(t)
	var s engine.State = b
	for {
		prev := s
		var events []engine.Event
		s, events = seApply(t, s, engine.LegalActions(s)[0])
		if _, was := prev.(engine.Playing); !was {
			continue
		}
		if seCount[engine.RoundScored](events) == 0 {
			continue
		}
		want := engine.RoundStarted{Number: 2, Dealer: b.Dealer.Next()}
		if got := seLast(events); got != engine.Event(want) {
			t.Fatalf("last event = %#v, want %#v (events %#v)", got, want, events)
		}
		if n := len(events); n < 2 {
			t.Fatalf("events = %#v, want RoundScored before RoundStarted", events)
		} else if _, ok := events[n-2].(engine.RoundScored); !ok {
			t.Fatalf("event before RoundStarted is %#v, want RoundScored", events[n-2])
		}
		if seCount[engine.TrickStarted](events) != 0 {
			t.Errorf("the last trick of a round gave a TrickStarted: %#v", events)
		}
		return
	}
}

func TestStartedEventsTableChangesCarryNeither(t *testing.T) {
	t.Parallel()
	for _, c := range lcPhases(t) {
		left, events, err := engine.ApplyTable(c.state, 2, engine.Leave{StandIn: lcStandIn(2)})
		if err != nil {
			t.Fatalf("%s: Leave: %v", c.name, err)
		}
		if seCount[engine.RoundStarted](events)+seCount[engine.TrickStarted](events) != 0 {
			t.Errorf("%s: Leave gave events %#v", c.name, events)
		}
		_, events, err = engine.ApplyTable(left, 2, engine.TakeSeatBack{})
		if err != nil {
			t.Fatalf("%s: TakeSeatBack: %v", c.name, err)
		}
		if seCount[engine.RoundStarted](events)+seCount[engine.TrickStarted](events) != 0 {
			t.Errorf("%s: TakeSeatBack gave events %#v", c.name, events)
		}
	}
}

// TestStartedEventsWholeGames checks, at every move of a generated game, that
// the two events appear exactly where the specification says, and the counts
// over the whole game.
func TestStartedEventsWholeGames(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		g := playGame(t, nil)
		_, startEvents, err := engine.StartWithoutPregame(g.seed, aiSeats)
		if err != nil {
			t.Fatalf("StartWithoutPregame: %v", err)
		}
		if want := []engine.Event{engine.RoundStarted{Number: 1, Dealer: g.start.Dealer}}; !slices.Equal(startEvents, want) {
			t.Fatalf("start events %#v, want %#v", startEvents, want)
		}

		all := slices.Clone(startEvents)
		for i, m := range g.moves {
			all = append(all, m.events...)
			last := seLast(m.events)
			rounds := seCount[engine.RoundStarted](m.events)
			tricks := seCount[engine.TrickStarted](m.events)

			completesRound := seCount[engine.RoundScored](m.events) > 0
			completesTrick := seCount[engine.TrickWon](m.events) > 0
			_, chosen := m.action.(engine.ChooseTrump)

			wantRound := false
			_, wasBidding := m.before.(engine.Bidding)
			if after, ok := m.after.(engine.Bidding); ok && !wasBidding {
				wantRound = true
				if !completesRound {
					t.Fatalf("move %d: Bidding follows a change that scored no round", i)
				}
				if rs, ok := last.(engine.RoundStarted); !ok || rs.Number != after.Number || rs.Dealer != after.Dealer {
					t.Fatalf("move %d: last event %#v, want RoundStarted{%d, %d}", i, last, after.Number, after.Dealer)
				}
				if before, ok := m.before.(engine.Playing); ok {
					if after.Number != before.Number+1 || after.Dealer != before.Dealer.Next() {
						t.Fatalf("move %d: round %d dealer %d after round %d dealer %d", i, after.Number, after.Dealer, before.Number, before.Dealer)
					}
				}
			}
			if _, ok := m.after.(engine.Finished); ok && seCount[engine.GameFinished](m.events) != 1 {
				t.Fatalf("move %d: final round without one GameFinished", i)
			}
			if !wantRound && rounds != 0 {
				t.Fatalf("move %d (%T -> %T): %d RoundStarted, want none", i, m.before, m.after, rounds)
			}
			if wantRound && rounds != 1 {
				t.Fatalf("move %d: %d RoundStarted, want 1", i, rounds)
			}

			wantTrick := false
			if after, ok := m.after.(engine.Playing); ok {
				_, wasPlaying := m.before.(engine.Playing)
				if chosen || (wasPlaying && completesTrick) {
					wantTrick = true
					seat, _ := engine.ToAct(after)
					if ts, ok := last.(engine.TrickStarted); !ok || ts.Leader != seat {
						t.Fatalf("move %d: last event %#v, want TrickStarted{%d}", i, last, seat)
					}
					if completesTrick {
						tw := m.events[len(m.events)-2].(engine.TrickWon)
						if seat != tw.Trick.Winner {
							t.Fatalf("move %d: next leader %d, trick winner %d", i, seat, tw.Trick.Winner)
						}
					} else if _, ok := m.events[len(m.events)-2].(engine.TrumpChosen); !ok {
						t.Fatalf("move %d: TrickStarted not preceded by TrumpChosen", i)
					}
				}
			}
			if !wantTrick && tricks != 0 {
				t.Fatalf("move %d (%T -> %T): %d TrickStarted, want none", i, m.before, m.after, tricks)
			}
			if wantTrick && tricks != 1 {
				t.Fatalf("move %d: %d TrickStarted, want 1", i, tricks)
			}
		}

		// Whole-game counts.
		var numbers []int
		wantTricks := 0
		for _, hs := range specHandSizes {
			wantTricks += hs
		}
		started, gotTricks := 0, 0
		for _, e := range all {
			if rs, ok := e.(engine.RoundStarted); ok {
				numbers = append(numbers, rs.Number)
			}
			if _, ok := e.(engine.TrumpChosen); ok {
				started = 0
			}
			if _, ok := e.(engine.TrickStarted); ok {
				started++
				gotTricks++
			}
			if _, ok := e.(engine.TrickWon); ok {
				if started != 1 {
					t.Fatalf("TrickWon after %d TrickStarted, want exactly 1", started)
				}
				started = 0
			}
		}
		if len(numbers) != engine.Rounds {
			t.Fatalf("%d RoundStarted, want %d", len(numbers), engine.Rounds)
		}
		for i, n := range numbers {
			if n != i+1 {
				t.Fatalf("RoundStarted numbers %v, want 1 to %d in order", numbers, engine.Rounds)
			}
		}
		if gotTricks != wantTricks {
			t.Fatalf("%d TrickStarted, want %d", gotTricks, wantTricks)
		}
		if seCount[engine.RoundStarted](g.moves[len(g.moves)-1].events) != 0 {
			t.Fatalf("the final move carries a RoundStarted")
		}
	})
}
