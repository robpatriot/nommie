package simulator

import (
	"bytes"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// unsampled returns Reckoner with sampling off. These tests check the
// simulator, not how Reckoner plays, and sampling would only slow them.
func unsampled() reckoner.Player {
	set := reckoner.DefaultSettings()
	set.SampleDeals = 0
	return reckoner.New(set)
}

// failer is what both *testing.T and *rapid.T offer.
type failer interface {
	Helper()
	Fatalf(format string, args ...any)
}

func mustParse(t failer, spec string) Player {
	t.Helper()
	p, err := ParsePlayer(spec)
	if err != nil {
		t.Fatalf("ParsePlayer(%q): %v", spec, err)
	}
	return p
}

func mustHeader(t failer, games int, specs ...string) Header {
	t.Helper()
	var players [engine.Seats]Player
	for i, spec := range specs {
		players[i] = mustParse(t, spec)
	}
	h, err := NewHeader(Build{}, players, 1, games)
	if err != nil {
		t.Fatalf("NewHeader: %v", err)
	}
	return h
}

func TestSeatingIsBalanced(t *testing.T) {
	t.Parallel()
	a, b, c, d := "random", "reckoner", "reckoner:SideLength=0.6", "reckoner:RuffVoid=0.5"
	cases := map[string][]string{
		"four different":              {a, b, c, d},
		"one and three copies":        {a, b, b, b},
		"two and two":                 {a, b, a, b},
		"two copies and two others":   {a, b, a, c},
		"four copies":                 {c, c, c, c},
		"named differently but equal": {"reckoner", "reckoner:SideLength=0.3", "random", "reckoner:RuffVoid=0.5"},
	}
	for name, specs := range cases {
		for _, cycles := range []int{1, 3} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				cycle := mustHeader(t, 1, specs...).Cycle()
				h := mustHeader(t, cycle*cycles, specs...)
				if h.Games != cycle*cycles {
					t.Fatalf("games = %d, want %d", h.Games, cycle*cycles)
				}
				different, which := distinct(h.Players)
				n := len(different)

				var copies [engine.Seats]int
				for _, w := range which {
					copies[w]++
				}
				var seat [engine.Seats][engine.Seats]int
				// next[p][q] counts q at seat+1 of p, previous at seat-1,
				// opposite at seat+2.
				var next, previous, opposite [engine.Seats][engine.Seats]int
				for g := range h.Games {
					a := h.seating(g)
					for s, p := range a {
						seat[p][s]++
						next[p][a[(s+1)%engine.Seats]]++
						previous[p][a[(s+engine.Seats-1)%engine.Seats]]++
						opposite[p][a[(s+2)%engine.Seats]]++
					}
				}
				for p := range n {
					for s := 1; s < engine.Seats; s++ {
						if seat[p][s] != seat[p][0] {
							t.Errorf("player %d holds seats %v: not equally often", p, seat[p])
							break
						}
					}
					if want := h.Games * copies[p] / engine.Seats; seat[p][0] != want {
						t.Errorf("player %d holds seat 0 %d times, want %d", p, seat[p][0], want)
					}
					for q := range n {
						if q == p {
							continue
						}
						if next[p][q] != previous[p][q] || next[p][q] != opposite[p][q] {
							t.Errorf("player %d: player %d is left %d, right %d, opposite %d times", p, q, next[p][q], previous[p][q], opposite[p][q])
						}
						// A player named several times fills several seats, so
						// its count is in proportion to its copies.
						for _, counts := range [][engine.Seats][engine.Seats]int{next, previous, opposite} {
							for r := range n {
								if r == p || r == q {
									continue
								}
								if counts[p][q]*copies[r] != counts[p][r]*copies[q] {
									t.Errorf("player %d: players %d and %d are not met in proportion to their copies", p, q, r)
								}
							}
						}
					}
				}
			})
		}
	}
}

func factorial(n int) int {
	f := 1
	for i := 2; i <= n; i++ {
		f *= i
	}
	return f
}

func TestArrangements(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		var which [engine.Seats]int
		counts := map[int]int{}
		for i := range which {
			which[i] = rapid.IntRange(0, 3).Draw(t, "which")
			counts[which[i]]++
		}
		want := factorial(engine.Seats)
		for _, c := range counts {
			want /= factorial(c)
		}
		all := arrangements(which)
		if len(all) != want {
			t.Fatalf("%v: %d arrangements, want %d", which, len(all), want)
		}
		seen := map[arrangement]bool{}
		for _, a := range all {
			if seen[a] {
				t.Fatalf("%v: arrangement %v is listed twice", which, a)
			}
			seen[a] = true
			got := map[int]int{}
			for _, p := range a {
				got[p]++
			}
			if !reflect.DeepEqual(got, counts) {
				t.Fatalf("%v: arrangement %v does not seat the same players", which, a)
			}
		}
	})
}

func TestDistinct(t *testing.T) {
	t.Parallel()
	specs := []string{
		"random", "reckoner", "reckoner:SideLength=0.6", "reckoner:SideLength=0.3", "reckoner:RuffVoid=0.5",
		"a=reckoner", "b=reckoner", "a=reckoner:SideLength=0.3", "a=reckoner:SideLength=0.6", "a=random", "b=random",
	}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]Player
		var first []string
		for i := range players {
			spec := rapid.SampledFrom(specs).Draw(t, "player")
			players[i] = mustParse(t, spec)
			// "reckoner" and "reckoner:SideLength=0.3" are one configuration, under
			// each label alike.
			key := strings.Replace(spec, ":SideLength=0.3", "", 1)
			if !slices.Contains(first, key) {
				first = append(first, key)
			}
		}
		different, which := distinct(players)
		if len(different) != len(first) {
			t.Fatalf("%d distinct players, want %d", len(different), len(first))
		}
		for i, p := range players {
			d := different[which[i]]
			if d.Kind != p.Kind || d.Label != p.Label || !reflect.DeepEqual(d.Settings, p.Settings) {
				t.Fatalf("seat %d: player %+v is mapped to %+v", i, p, d)
			}
		}
		for i := range which {
			if which[i] > i {
				t.Fatalf("distinct players are not numbered in the order first named: %v", which)
			}
		}
	})
}

// panicking fails every move with a panic.
type panicking struct{}

func (panicking) Bid(engine.BiddingView, *rand.Rand) int { panic("bid") }
func (panicking) ChooseTrump(engine.TrumpSelectionView, *rand.Rand) engine.Trump {
	panic("trump")
}
func (panicking) PlayCard(engine.PlayingView, *rand.Rand) engine.Card { panic("card") }

// illegal answers every move with one the view does not offer.
type illegal struct{}

func (illegal) Bid(engine.BiddingView, *rand.Rand) int { return -1 }
func (illegal) ChooseTrump(engine.TrumpSelectionView, *rand.Rand) engine.Trump {
	return engine.Trump(0)
}
func (illegal) PlayCard(engine.PlayingView, *rand.Rand) engine.Card { return engine.Card{} }

func TestFaultsAreCountedForTheSeatThatMadeThem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		players [engine.Seats]ai.Player
		faulty  [engine.Seats]bool
	}{
		{"panic", [engine.Seats]ai.Player{nil, nil, panicking{}, nil}, [engine.Seats]bool{false, false, true, false}},
		{"illegal", [engine.Seats]ai.Player{illegal{}, nil, nil, nil}, [engine.Seats]bool{true, false, false, false}},
		{"two seats", [engine.Seats]ai.Player{nil, panicking{}, nil, illegal{}}, [engine.Seats]bool{false, true, false, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			game, err := play(engine.Seed{9}, tt.players)
			if err != nil {
				t.Fatalf("play: %v", err)
			}
			if len(game.Winners) == 0 {
				t.Error("the game did not finish with a winner")
			}
			if game.Faults == nil {
				t.Fatal("Faults is nil, but players made faulty moves")
			}
			for seat, faulty := range tt.faulty {
				if faulty && game.Faults[seat] == 0 {
					t.Errorf("seat %d made faulty moves, but %d were counted", seat, game.Faults[seat])
				}
				if !faulty && game.Faults[seat] != 0 {
					t.Errorf("seat %d made no faulty move, but %d were counted", seat, game.Faults[seat])
				}
			}
		})
	}
}

func TestNoFaultsLeavesFaultsNil(t *testing.T) {
	t.Parallel()
	game, err := play(engine.Seed{9}, [engine.Seats]ai.Player{})
	if err != nil {
		t.Fatal(err)
	}
	if game.Faults != nil {
		t.Errorf("Faults = %v, want nil", *game.Faults)
	}
}

// drifting chooses among the legal moves by a counter that is shared by every
// play and never reset: the stand-in for a player that reads something other
// than its seed. It always makes legal moves.
type drifting struct{ calls *atomic.Int64 }

func (d drifting) pick(n int) int { return int(d.calls.Add(1) % int64(n)) }

func (d drifting) Bid(view engine.BiddingView, _ *rand.Rand) int {
	var allowed []int
	for _, o := range view.Options {
		if o.Reason == 0 {
			allowed = append(allowed, o.Tricks)
		}
	}
	return allowed[d.pick(len(allowed))]
}

func (d drifting) ChooseTrump(view engine.TrumpSelectionView, _ *rand.Rand) engine.Trump {
	return view.Choices[d.pick(len(view.Choices))]
}

func (d drifting) PlayCard(view engine.PlayingView, _ *rand.Rand) engine.Card {
	return view.Playable[d.pick(len(view.Playable))]
}

// steady is drifting without the drift: it takes its choice from the rng it is
// given, as a player must.
type steady struct{}

func (steady) Bid(view engine.BiddingView, rng *rand.Rand) int {
	var allowed []int
	for _, o := range view.Options {
		if o.Reason == 0 {
			allowed = append(allowed, o.Tricks)
		}
	}
	return allowed[rng.IntN(len(allowed))]
}

func (steady) ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	return view.Choices[rng.IntN(len(view.Choices))]
}

func (steady) PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card {
	return view.Playable[rng.IntN(len(view.Playable))]
}

// The replay comparison (one game played twice, compared) must catch a player
// whose choices depend on anything but the seed.
func TestReplayComparisonCatchesStateOutsideTheSeed(t *testing.T) {
	t.Parallel()
	seed := engine.Seed{3}
	same := func(players [engine.Seats]ai.Player) bool {
		a, err := play(seed, players)
		if err != nil {
			t.Fatal(err)
		}
		b, err := play(seed, players)
		if err != nil {
			t.Fatal(err)
		}
		return reflect.DeepEqual(a, b)
	}

	var calls atomic.Int64
	d := drifting{&calls}
	if same([engine.Seats]ai.Player{d, d, d, d}) {
		t.Error("two plays of one game agree although the players kept state between them")
	}
	if !same([engine.Seats]ai.Player{steady{}, steady{}, steady{}, steady{}}) {
		t.Error("two plays of one game differ for players that use only their seed")
	}
}

func TestReportTotals(t *testing.T) {
	t.Parallel()
	specs := []string{"random", "reckoner", "reckoner:SideLength=0.6", "reckoner:RuffVoid=0.5"}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]Player
		for i := range players {
			players[i] = mustParse(t, rapid.SampledFrom(specs).Draw(t, "player"))
		}
		h, err := NewHeader(Build{}, players, 1, rapid.IntRange(1, 30).Draw(t, "games"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewReport(h)
		if err != nil {
			t.Fatal(err)
		}
		var scoreTotal int
		for g := range h.Games {
			var game Game
			game.Number = g
			for seat := range game.Scores {
				game.Scores[seat] = rapid.IntRange(0, 300).Draw(t, "score")
				scoreTotal += game.Scores[seat]
			}
			// Winners: a non-empty set of seats, in order.
			for seat := range engine.Seats {
				if rapid.Bool().Draw(t, "winner") {
					game.Winners = append(game.Winners, seat)
				}
			}
			if len(game.Winners) == 0 {
				game.Winners = []int{rapid.IntRange(0, engine.Seats-1).Draw(t, "sole winner")}
			}
			if err := s.Add(game); err != nil {
				t.Fatal(err)
			}
		}
		if s.Games != h.Games {
			t.Fatalf("Games = %d, want %d", s.Games, h.Games)
		}
		different, _ := distinct(h.Players)
		if len(s.Standings) != len(different) {
			t.Fatalf("%d standings for %d distinct players", len(s.Standings), len(different))
		}
		var seats, score int
		var wins float64
		for _, st := range s.Standings {
			seats += st.Seats
			score += st.Score
			wins += st.Wins
		}
		if seats != engine.Seats*h.Games {
			t.Errorf("seats total %d, want %d", seats, engine.Seats*h.Games)
		}
		if score != scoreTotal {
			t.Errorf("scores total %d, want %d", score, scoreTotal)
		}
		if d := wins - float64(h.Games); d > 1e-9 || d < -1e-9 {
			t.Errorf("wins total %v, want %d", wins, h.Games)
		}
	})
}

func TestReportJointWinsAreSplitEqually(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 1, "random", "reckoner", "reckoner:SideLength=0.6", "reckoner:RuffVoid=0.5")
	s, err := NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	seating := h.seating(0)
	if err := s.Add(Game{Scores: [engine.Seats]int{10, 10, 5, 10}, Winners: []int{0, 1, 3}}); err != nil {
		t.Fatal(err)
	}
	for seat, p := range seating {
		want := 0.0
		if seat != 2 {
			want = 1.0 / 3
		}
		if got := s.Standings[p].Wins; got < want-1e-9 || got > want+1e-9 {
			t.Errorf("seat %d: wins = %v, want %v", seat, got, want)
		}
	}
}

func TestReportFaultsAreCountedPerPlayer(t *testing.T) {
	t.Parallel()
	h := mustHeader(t, 1, "random", "reckoner", "reckoner:SideLength=0.6", "reckoner:RuffVoid=0.5")
	s, err := NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	seating := h.seating(0)
	if err := s.Add(Game{Winners: []int{0}, Faults: &[engine.Seats]int{0, 2, 0, 5}}); err != nil {
		t.Fatal(err)
	}
	for seat, p := range seating {
		want := [engine.Seats]int{0, 2, 0, 5}[seat]
		if got := s.Standings[p].Faults; got != want {
			t.Errorf("seat %d: faults = %d, want %d", seat, got, want)
		}
	}
}

func TestPrintMarksFaultyRuns(t *testing.T) {
	t.Parallel()
	const marker = "not valid for comparison"
	h := mustHeader(t, 1, "random", "reckoner", "reckoner:SideLength=0.6", "reckoner:RuffVoid=0.5")

	clean, err := NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := clean.Add(Game{Scores: [engine.Seats]int{1, 2, 3, 4}, Winners: []int{3}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := clean.Print(&out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), marker) {
		t.Errorf("a clean run is marked:\n%s", out.String())
	}
	for _, p := range h.Players {
		if !strings.Contains(out.String(), p.Name) {
			t.Errorf("the summary does not name %q:\n%s", p.Name, out.String())
		}
	}

	faulty, err := NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := faulty.Add(Game{Winners: []int{0}, Faults: &[engine.Seats]int{0, 0, 1, 0}}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := faulty.Print(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), marker) {
		t.Errorf("a faulty run is not marked:\n%s", out.String())
	}
}
