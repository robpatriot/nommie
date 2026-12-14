package reckoner_test

import (
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// dealSnapshot holds the views of every seat at the deal of a round, once
// trump is chosen and before any card is played.
type dealSnapshot struct {
	seats     [engine.Seats]engine.PlayingView
	spectator engine.PlayingView
}

// dealGame plays a game through the engine's legal actions, choosing each at
// random, until the given number of rounds have reached their deal. It returns
// the views at each deal, and a view of seat 0 with a card on the trick and one
// with a completed trick.
func dealGame(t *rapid.T, rounds int) (deals []dealSnapshot, midTrick, afterTrick engine.PlayingView) {
	var seed engine.Seed
	for i := range seed {
		seed[i] = rapid.Byte().Draw(t, "seed byte")
	}
	var occupants [engine.Seats]engine.Occupant
	for i := range occupants {
		occupants[i] = engine.AI{Personality: "reckoner", Difficulty: "normal"}
	}
	bidding, _, err := engine.StartWithoutPregame(seed, occupants)
	if err != nil {
		t.Fatalf("StartWithoutPregame: %v", err)
	}
	var state engine.State = bidding
	var haveMid, haveAfter bool
	captured := map[int]bool{}
	for step := 0; len(deals) < rounds || !haveMid || !haveAfter; step++ {
		if step > 5000 {
			t.Fatal("the game did not reach the states needed")
		}
		if view, ok := engine.ViewFor(state, engine.SeatViewer(0)).(engine.PlayingView); ok {
			switch {
			case len(view.Tricks) == 0 && len(view.Plays) == 0:
				if !captured[view.Number] && len(deals) < rounds {
					captured[view.Number] = true
					var snap dealSnapshot
					for s := range engine.Seats {
						snap.seats[s] = engine.ViewFor(state, engine.SeatViewer(engine.Seat(s))).(engine.PlayingView)
					}
					snap.spectator = engine.ViewFor(state, engine.Spectator()).(engine.PlayingView)
					deals = append(deals, snap)
				}
			case len(view.Plays) > 0 && !haveMid:
				midTrick, haveMid = view, true
			case len(view.Tricks) > 0 && len(view.Plays) == 0 && !haveAfter:
				afterTrick, haveAfter = view, true
			}
		}
		seat, ok := engine.ToAct(state)
		if !ok {
			t.Fatal("the game ended before the states needed")
		}
		actions := engine.LegalActions(state)
		action := actions[rapid.IntRange(0, len(actions)-1).Draw(t, "action")]
		state, _, err = engine.Apply(state, seat, action)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}
	return deals, midTrick, afterTrick
}

func settingsGen() *rapid.Generator[reckoner.Settings] {
	return rapid.Custom(func(t *rapid.T) reckoner.Settings {
		unit := func(name string) float64 { return rapid.Float64Range(0, 1).Draw(t, name) }
		if rapid.Bool().Draw(t, "defaults") {
			return reckoner.DefaultSettings()
		}
		set := reckoner.DefaultSettings()
		set.LaterRoundDiscount = unit("later")
		set.TrumpLaterDiscount = unit("trumpLater")
		set.SuitLedChance = unit("suitLed")
		set.RuffVoid = unit("ruff")
		set.SideLength = unit("side")
		set.FollowDiscount = unit("follow")
		set.NoTrumpsChance = unit("noTrumps")
		return set
	})
}

// Criteria 1 and 3.
func TestDealWorthGivesOneChanceInRangeForEachCardInOrder(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		player := reckoner.New(settingsGen().Draw(t, "settings"))
		deals, _, _ := dealGame(t, rapid.IntRange(1, engine.Rounds).Draw(t, "rounds"))
		for _, deal := range deals {
			for s, view := range deal.seats {
				for _, chose := range []bool{true, false} {
					handBefore := slices.Clone(view.Hand)
					got, err := player.DealWorth(view, chose)
					if err != nil {
						t.Fatalf("seat %d, hand %d, trump %v, chose %v: %v", s, view.HandSize, view.Trump, chose, err)
					}
					if len(got) != len(view.Hand) {
						t.Fatalf("%d values for a hand of %d", len(got), len(view.Hand))
					}
					for i, cw := range got {
						if cw.Card != view.Hand[i] {
							t.Fatalf("value %d is for %v, the hand's card %d is %v", i, cw.Card, i, view.Hand[i])
						}
						if !(cw.Chance >= 0 && cw.Chance <= 1) {
							t.Fatalf("chance %v for %v is outside 0 to 1 (hand %d, trump %v, chose %v)", cw.Chance, cw.Card, view.HandSize, view.Trump, chose)
						}
					}
					if !slices.Equal(handBefore, view.Hand) {
						t.Fatalf("the hand changed from %v to %v", handBefore, view.Hand)
					}
					again, err := player.DealWorth(view, chose)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, again) {
						t.Fatalf("two calls gave %v and %v", got, again)
					}
					if !slices.Equal(handBefore, view.Hand) {
						t.Fatalf("the hand changed by the second call")
					}
				}
			}
		}
	})
}

// Criterion 2.
func TestDealWorthRefusesAViewOfPlay(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		player := reckoner.New(settingsGen().Draw(t, "settings"))
		deals, mid, after := dealGame(t, 1)
		for name, view := range map[string]engine.PlayingView{
			"a card on the trick":   mid,
			"a completed trick":     after,
			"a viewer with no seat": deals[0].spectator,
		} {
			for _, chose := range []bool{true, false} {
				got, err := player.DealWorth(view, chose)
				if err == nil {
					t.Fatalf("%s: no error", name)
				}
				if got != nil {
					t.Fatalf("%s: values %v with an error", name, got)
				}
			}
		}
	})
}

// A trump that no unseen card can beat is a certain winner, and no setting
// scales its chance.
func TestDealWorthGivesACertainWinnerExactlyOneChance(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		unit := func(name string) float64 { return rapid.Float64Range(0, 1).Draw(t, name) }
		set := reckoner.Settings{
			LaterRoundDiscount: unit("later"),
			TrumpLaterDiscount: unit("trumpLater"),
			SuitLedChance:      unit("suitLed"),
			RuffVoid:           unit("ruff"),
			SideLength:         unit("side"),
			FollowDiscount:     unit("follow"),
			NoTrumpsChance:     unit("noTrumps"),
			BidPressure:        unit("pressure"),
			MinBidScale:        unit("minScale"),
			MaxBidScale:        unit("maxScale"),
		}
		player := reckoner.New(set)
		deals, _, _ := dealGame(t, rapid.IntRange(1, engine.Rounds).Draw(t, "rounds"))
		for _, deal := range deals {
			for s, view := range deal.seats {
				suit, ok := view.Trump.Suit()
				if !ok {
					continue
				}
				// At the deal no card has been played, so the ace of trumps is
				// the highest trump not yet seen.
				best := engine.Card{Rank: engine.Ace, Suit: suit}
				if !slices.Contains(view.Hand, best) {
					continue
				}
				for _, chose := range []bool{false, true} {
					got, err := player.DealWorth(view, chose)
					if err != nil {
						t.Fatal(err)
					}
					for _, cw := range got {
						if cw.Card == best && cw.Chance != 1 {
							t.Fatalf("seat %d, trump %v, chose %v: %v has chance %v, want exactly 1 (settings %+v)", s, view.Trump, chose, best, cw.Chance, set)
						}
					}
				}
			}
		}
	})
}
