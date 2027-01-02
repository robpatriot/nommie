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
						if seat != tw.Winner {
							t.Fatalf("move %d: next leader %d, trick winner %d", i, seat, tw.Winner)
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
