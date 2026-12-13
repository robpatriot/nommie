package ai_test

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// biddingViews returns the view of each state in which a seat is to bid,
// as that seat sees it.
func biddingViews(states []engine.State) []engine.BiddingView {
	var views []engine.BiddingView
	for _, state := range states {
		seat, due := engine.ToAct(state)
		if !due {
			continue
		}
		if view, ok := engine.ViewFor(state, engine.SeatViewer(seat)).(engine.BiddingView); ok {
			views = append(views, view)
		}
	}
	return views
}

func playersWith(set ai.Settings) [engine.Seats]ai.Player {
	var players [engine.Seats]ai.Player
	for i := range players {
		players[i] = ai.NewRulePlayer(set)
	}
	return players
}

// probeViews returns the bidding views reached in games played by the default
// player on a few fixed seeds.
func probeViews(t reporter) []engine.BiddingView {
	t.Helper()
	var all []engine.BiddingView
	for _, seed := range fixedSeeds[:3] {
		all = append(all, biddingViews(playWith(t, seed, playersWith(ai.DefaultSettings())))...)
	}
	return all
}

func withProbe(lead, follow, minHand, maxHand int) ai.Settings {
	s := ai.DefaultSettings()
	s.LeadBidShift = lead
	s.FollowBidShift = follow
	s.ShiftMinHand = minHand
	s.ShiftMaxHand = maxHand
	return s
}

// wantProbed is the bid the probe is specified to make when the unshifted bid
// is n.
func wantProbed(view engine.BiddingView, n int, set ai.Settings) int {
	if view.HandSize < set.ShiftMinHand || view.HandSize > set.ShiftMaxHand {
		return n
	}
	shift := set.LeadBidShift
	for _, e := range view.Bids {
		if e.Tricks >= n {
			shift = set.FollowBidShift
			break
		}
	}
	for _, o := range view.Options {
		if o.Reason == 0 && o.Tricks == n+shift {
			return n + shift
		}
	}
	return n
}

// bidsOf returns the bids of a default player and of a player with the probe
// settings on one view, each with a random source of the same seed.
func bidsOf(view engine.BiddingView, set ai.Settings, rngSeed uint64) (n, b int) {
	n = ai.NewRulePlayer(ai.DefaultSettings()).Bid(view, rand.New(rand.NewPCG(rngSeed, 7)))
	b = ai.NewRulePlayer(set).Bid(view, rand.New(rand.NewPCG(rngSeed, 7)))
	return n, b
}

func TestProbeBidRelationOnFixedShifts(t *testing.T) {
	t.Parallel()
	views := probeViews(t)
	if len(views) == 0 {
		t.Fatal("no bidding views")
	}
	cases := []struct {
		name                           string
		lead, follow, minHand, maxHand int
	}{
		{"lead +1", 1, 0, 2, 13},
		{"lead -1", -1, 0, 2, 13},
		{"follow +1", 0, 1, 2, 13},
		{"follow -1", 0, -1, 2, 13},
		{"both +1", 1, 1, 2, 13},
		{"both -1", -1, -1, 2, 13},
		{"lead +1 follow -1", 1, -1, 2, 13},
		{"lead -1 follow +1", -1, 1, 2, 13},
		{"lead +2 follow -2", 2, -2, 2, 13},
		{"small hands", 1, -1, 2, 5},
		{"middle hands", 1, -1, 6, 9},
		{"large hands", 1, -1, 10, 13},
		{"single size", 1, -1, 7, 7},
		{"empty range", 1, -1, 9, 6},
		{"no shift in a narrow range", 0, 0, 5, 9},
		{"always illegal", 40, -40, 2, 13},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			set := withProbe(c.lead, c.follow, c.minHand, c.maxHand)
			moved, kept := 0, 0
			for i, view := range views {
				n, b := bidsOf(view, set, uint64(i))
				if want := wantProbed(view, n, set); b != want {
					t.Fatalf("round %d hand %d bids %v: default bid %d, probe bid %d, want %d",
						view.Number, view.HandSize, view.Bids, n, b, want)
				}
				if b != n {
					moved++
				} else {
					kept++
				}
			}
			if c.name == "empty range" || c.name == "always illegal" || c.name == "no shift in a narrow range" {
				if moved != 0 {
					t.Errorf("%d bids moved, want none", moved)
				}
				return
			}
			if moved == 0 {
				t.Errorf("no bid moved in %d views: the case tests nothing", len(views))
			}
			if kept == 0 {
				t.Errorf("every bid of %d views moved", len(views))
			}
		})
	}
}

// TestProbeHandSizeBoundsAreInclusive checks that a shift applies at exactly
// ShiftMinHand and ShiftMaxHand and not one size outside them.
func TestProbeHandSizeBoundsAreInclusive(t *testing.T) {
	t.Parallel()
	views := probeViews(t)
	for size := 2; size <= 13; size++ {
		set := withProbe(1, 1, size, size)
		for i, view := range views {
			n, b := bidsOf(view, set, uint64(i))
			if view.HandSize != size && b != n {
				t.Fatalf("hand size %d moved with range %d to %d: %d to %d", view.HandSize, size, size, n, b)
			}
		}
	}
	for size := 2; size <= 13; size++ {
		set := withProbe(1, 1, size, size)
		movedAtSize := false
		for i, view := range views {
			if view.HandSize != size {
				continue
			}
			n, b := bidsOf(view, set, uint64(i))
			if want := wantProbed(view, n, set); b != want {
				t.Fatalf("hand size %d: bid %d, want %d", size, b, want)
			}
			movedAtSize = movedAtSize || b != n
		}
		if !movedAtSize {
			t.Errorf("no bid moved at hand size %d: the bound is untested", size)
		}
	}
}

func TestProbeBidRelationHoldsForAnySettings(t *testing.T) {
	t.Parallel()
	views := probeViews(t)
	rapid.Check(t, func(t *rapid.T) {
		lead := rapid.IntRange(-4, 4).Draw(t, "lead")
		follow := rapid.IntRange(-4, 4).Draw(t, "follow")
		minHand := rapid.IntRange(0, 15).Draw(t, "min")
		maxHand := rapid.IntRange(0, 15).Draw(t, "max")
		set := withProbe(lead, follow, minHand, maxHand)
		i := rapid.IntRange(0, len(views)-1).Draw(t, "view")
		rngSeed := rapid.Uint64().Draw(t, "rng")
		n, b := bidsOf(views[i], set, rngSeed)
		if want := wantProbed(views[i], n, set); b != want {
			t.Fatalf("round %d hand %d bids %v: default bid %d, probe bid %d, want %d",
				views[i].Number, views[i].HandSize, views[i].Bids, n, b, want)
		}
	})
}

// TestRulePlayerWithProbeMakesLegalMovesAndReplays plays whole games with the
// four probe fields at any values: no move faults, and the same seed gives the
// same game.
func TestRulePlayerWithProbeMakesLegalMovesAndReplays(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		set := withProbe(
			rapid.IntRange(-14, 14).Draw(t, "lead"),
			rapid.IntRange(-14, 14).Draw(t, "follow"),
			rapid.IntRange(-2, 15).Draw(t, "min"),
			rapid.IntRange(-2, 15).Draw(t, "max"),
		)
		seed := seedGen().Draw(t, "seed")
		first := playWith(t, seed, playersWith(set))
		again := playWith(t, seed, playersWith(set))
		if !reflect.DeepEqual(first, again) {
			t.Fatal("the same seed gave a different game")
		}
		if _, ok := first[len(first)-1].(engine.Finished); !ok {
			t.Fatalf("game ended in %T", first[len(first)-1])
		}
	})
}
