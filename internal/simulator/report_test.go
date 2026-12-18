package simulator_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

// tb is what both *testing.T and *rapid.T offer.
type tb interface {
	Helper()
	Fatalf(format string, args ...any)
}

func mustPlayer(t tb, spec string) simulator.Player {
	t.Helper()
	p, err := simulator.ParsePlayer(spec)
	if err != nil {
		t.Fatalf("ParsePlayer(%q): %v", spec, err)
	}
	return p
}

func makeHeader(t tb, seed uint64, games int, specs ...string) simulator.Header {
	t.Helper()
	var players [engine.Seats]simulator.Player
	for i, spec := range specs {
		players[i] = mustPlayer(t, spec)
	}
	h, err := simulator.NewHeader(testBuild, players, seed, games)
	if err != nil {
		t.Fatalf("NewHeader: %v", err)
	}
	return h
}

func mustReport(t tb, h simulator.Header) simulator.Report {
	t.Helper()
	r, err := simulator.NewReport(h)
	if err != nil {
		t.Fatalf("NewReport: %v", err)
	}
	return r
}

func addGames(t tb, r *simulator.Report, games ...simulator.Game) {
	t.Helper()
	for _, g := range games {
		if err := r.Add(g); err != nil {
			t.Fatalf("Add(game %d): %v", g.Number, err)
		}
	}
}

// seatingsOf returns, for each game of a run, which different player holds
// each seat. It reads them from the report itself: a game with the scores 1,
// 2, 4 and 8 gives each player a total whose binary digits are its seats.
func seatingsOf(t tb, h simulator.Header) [][engine.Seats]int {
	t.Helper()
	r := mustReport(t, h)
	previous := make([]int, len(r.Standings))
	out := make([][engine.Seats]int, h.Games)
	for n := range h.Games {
		addGames(t, &r, simulator.Game{Number: n, Scores: [engine.Seats]int{1, 2, 4, 8}, Winners: []int{0}})
		for p, standing := range r.Standings {
			delta := standing.Score - previous[p]
			previous[p] = standing.Score
			for seat := range engine.Seats {
				if delta>>seat&1 == 1 {
					out[n][seat] = p
				}
			}
		}
	}
	return out
}

// shares returns the share of the win each seat holds in a game.
func shares(g simulator.Game) [engine.Seats]float64 {
	var s [engine.Seats]float64
	for _, w := range g.Winners {
		s[w] = 1 / float64(len(g.Winners))
	}
	return s
}

// checkSample compares a sample with the numbers it should hold, working
// the mean and deviation from the definitions.
func checkSample(t tb, what string, got simulator.Sample, want []float64) {
	t.Helper()
	if got.N() != len(want) {
		t.Fatalf("%s: %d numbers, want %d", what, got.N(), len(want))
	}
	var sum float64
	for _, x := range want {
		sum += x
	}
	mean := 0.0
	if len(want) > 0 {
		mean = sum / float64(len(want))
	}
	deviation := 0.0
	if len(want) >= 2 {
		var squares float64
		for _, x := range want {
			squares += (x - mean) * (x - mean)
		}
		deviation = math.Sqrt(squares / float64(len(want)-1))
	}
	if !near(got.Mean(), mean, 1e-9) {
		t.Fatalf("%s: mean %v, want %v", what, got.Mean(), mean)
	}
	if !near(got.Deviation(), deviation, 1e-9) {
		t.Fatalf("%s: deviation %v, want %v", what, got.Deviation(), deviation)
	}
}

func TestNewReport(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	r, err := simulator.NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	if r.Games != 0 || len(r.Standings) != 2 {
		t.Errorf("new report: %d games and %d standings", r.Games, len(r.Standings))
	}

	invalid := map[string]func(h *simulator.Header){
		"wrong format":        func(h *simulator.Header) { h.Format = "nommie-simulator/0" },
		"not a cycle":         func(h *simulator.Header) { h.Games = 3 },
		"zero games":          func(h *simulator.Header) { h.Games = 0 },
		"unknown kind":        func(h *simulator.Header) { h.Players[1].Kind = "other" },
		"reckoner no setting": func(h *simulator.Header) { h.Players[0].Settings = nil },
	}
	for name, change := range invalid {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bad := h
			change(&bad)
			if r, err := simulator.NewReport(bad); err == nil {
				t.Errorf("NewReport accepted the header and gave %+v", r)
			}
		})
	}
}

func TestAddRefusesWhatItCannotTakeAndChangesNothing(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 2, "random", "random", "random", "random")
	if h.Games != 2 {
		t.Fatalf("games = %d", h.Games)
	}
	first := simulator.Game{Number: 0, Scores: [engine.Seats]int{4, 3, 2, 1}, Winners: []int{0}}
	next := simulator.Game{Number: 1, Scores: [engine.Seats]int{1, 5, 2, 3}, Winners: []int{1}}
	twin := func() simulator.Report {
		r := mustReport(t, h)
		addGames(t, &r, first)
		return r
	}
	with := func(change func(g *simulator.Game)) simulator.Game {
		g := next
		change(&g)
		return g
	}
	tests := []struct {
		name string
		game simulator.Game
	}{
		{"the same number again", with(func(g *simulator.Game) { g.Number = 0 })},
		{"a number ahead", with(func(g *simulator.Game) { g.Number = 2 })},
		{"a negative number", with(func(g *simulator.Game) { g.Number = -1 })},
		{"no winners", with(func(g *simulator.Game) { g.Winners = nil })},
		{"empty winners", with(func(g *simulator.Game) { g.Winners = []int{} })},
		{"five winners", with(func(g *simulator.Game) { g.Winners = []int{0, 1, 2, 3, 0} })},
		{"seat 4", with(func(g *simulator.Game) { g.Winners = []int{4} })},
		{"seat -1", with(func(g *simulator.Game) { g.Winners = []int{-1} })},
		{"a good seat and a bad one", with(func(g *simulator.Game) { g.Winners = []int{0, 7} })},
		{"a seat twice", with(func(g *simulator.Game) { g.Winners = []int{1, 1} })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, untouched := twin(), twin()
			if err := got.Add(tt.game); err == nil {
				t.Fatal("Add returned no error")
			}
			if !reflect.DeepEqual(got, untouched) {
				t.Errorf("a refused game changed the report:\n%+v\nwas\n%+v", got, untouched)
			}
			// The report is still usable.
			if err := got.Add(next); err != nil {
				t.Errorf("the next game was refused after a refused one: %v", err)
			}
		})
	}

	t.Run("a game at the end of the run", func(t *testing.T) {
		t.Parallel()
		got := twin()
		addGames(t, &got, next)
		untouched := twin()
		addGames(t, &untouched, next)
		if err := got.Add(simulator.Game{Number: 2, Scores: [engine.Seats]int{1, 2, 3, 4}, Winners: []int{3}}); err == nil {
			t.Error("Add took a game numbered beyond the run")
		}
		if !reflect.DeepEqual(got, untouched) {
			t.Error("a refused game changed the report")
		}
	})

	t.Run("winners that are allowed", func(t *testing.T) {
		t.Parallel()
		for _, winners := range [][]int{{0}, {3}, {2, 0}, {0, 1, 2, 3}, {3, 2, 1, 0}} {
			r := twin()
			if err := r.Add(with(func(g *simulator.Game) { g.Winners = winners })); err != nil {
				t.Errorf("winners %v refused: %v", winners, err)
			}
		}
	})
}

// The standings are in the order the players were first named.
func TestStandingsAreInTheOrderFirstNamed(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "random", "reckoner:SampleDeals=0", "random", "reckoner:SampleDeals=0")
	r := mustReport(t, h)
	var scoreTotal int
	for n := range h.Games {
		g := simulator.Game{Number: n, Scores: [engine.Seats]int{n, 2 * n, 3, 4}, Winners: []int{n % 4}}
		scoreTotal += g.Scores[0] + g.Scores[1] + g.Scores[2] + g.Scores[3]
		addGames(t, &r, g)
	}
	if len(r.Standings) != 2 {
		t.Fatalf("%d standings", len(r.Standings))
	}
	if r.Standings[0].Player.Name != "random" || r.Standings[1].Player.Name != "reckoner:SampleDeals=0" {
		t.Errorf("standings are for %q and %q, want random then reckoner", r.Standings[0].Player.Name, r.Standings[1].Player.Name)
	}
	for i, s := range r.Standings {
		if s.Seats != 2*h.Games {
			t.Errorf("standing %d holds %d seats, want %d", i, s.Seats, 2*h.Games)
		}
	}
	if got := r.Standings[0].Score + r.Standings[1].Score; got != scoreTotal {
		t.Errorf("scores total %d, want %d", got, scoreTotal)
	}
}

// There is one pair for each two different players, in order of their indexes.
func TestPairsAreEachPairOfDifferentPlayersInOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		specs []string
		want  [][2]int
	}{
		{"four", []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5"}, [][2]int{{0, 1}, {0, 2}, {0, 3}, {1, 2}, {1, 3}, {2, 3}}},
		{"three", []string{"reckoner:SampleDeals=0", "random", "random", "reckoner:SampleDeals=0,RuffVoid=0.5"}, [][2]int{{0, 1}, {0, 2}, {1, 2}}},
		{"two", []string{"reckoner:SampleDeals=0", "random", "random", "random"}, [][2]int{{0, 1}}},
		{"two labelled copies", []string{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0"}, [][2]int{{0, 1}}},
		{"one", []string{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"}, nil},
		{"one labelled", []string{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := mustReport(t, makeHeader(t, 1, 1, tt.specs...))
			var got [][2]int
			for _, p := range r.Pairs {
				got = append(got, [2]int{p.First, p.Second})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("pairs %v, want %v", got, tt.want)
			}
		})
	}
}

// ruleGame returns a game of a header whose first player holds seat s, with
// the numbers given for the seats counted on from s: the player's own, then
// the one to its left, opposite and to its right.
func ruleGame(number, s int, scores [engine.Seats]int, winners ...int) simulator.Game {
	g := simulator.Game{Number: number}
	for k := range engine.Seats {
		g.Scores[(s+k)%engine.Seats] = scores[k]
	}
	for _, w := range winners {
		g.Winners = append(g.Winners, (s+w)%engine.Seats)
	}
	return g
}

// seatOf returns the seat the first player holds in game 0.
func seatOf(t tb, h simulator.Header) int {
	t.Helper()
	for seat, p := range seatingsOf(t, h)[0] {
		if p == 0 {
			return seat
		}
	}
	t.Fatalf("the first player holds no seat")
	return 0
}

// A pair's differences in score and in share of wins, worked by hand.
func TestPairWorkedExamples(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	s := seatOf(t, h)
	tests := []struct {
		name        string
		game        simulator.Game
		score, wins float64
	}{
		{"one winner", ruleGame(0, s, [engine.Seats]int{10, 4, 7, 1}, 0), 10 - 4, 1 - 0},
		{"joint winners", ruleGame(0, s, [engine.Seats]int{10, 10, 7, 1}, 0, 1), 10 - 6, 0.5 - 0.5/3},
		{"the other player wins", ruleGame(0, s, [engine.Seats]int{2, 8, 5, 3}, 2), 2 - 16.0/3, 0 - 1.0/3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := mustReport(t, h)
			addGames(t, &r, tt.game)
			if len(r.Pairs) != 1 {
				t.Fatalf("%d pairs", len(r.Pairs))
			}
			p := r.Pairs[0]
			if p.Score.N() != 1 || p.Wins.N() != 1 {
				t.Errorf("samples hold %d and %d numbers, want 1 each", p.Score.N(), p.Wins.N())
			}
			if !near(p.Score.Mean(), tt.score, 1e-9) {
				t.Errorf("score difference %v, want %v", p.Score.Mean(), tt.score)
			}
			if !near(p.Wins.Mean(), tt.wins, 1e-9) {
				t.Errorf("wins difference %v, want %v", p.Wins.Mean(), tt.wins)
			}
		})
	}
}

// A pair's difference is taken within each game: two games make two numbers
// in the sample, not one total.
func TestPairHoldsOneNumberForEachGame(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	seatings := seatingsOf(t, h)
	r := mustReport(t, h)
	var want []float64
	for n, seating := range seatings[:3] {
		var s int
		for seat, p := range seating {
			if p == 0 {
				s = seat
			}
		}
		g := ruleGame(n, s, [engine.Seats]int{10 * (n + 1), 4, 7, 1}, 0)
		want = append(want, float64(10*(n+1))-4)
		addGames(t, &r, g)
	}
	checkSample(t, "pair score", r.Pairs[0].Score, want)
	checkSample(t, "pair wins", r.Pairs[0].Wins, []float64{1, 1, 1})
}

func TestRelationsAreInOrder(t *testing.T) {
	t.Parallel()
	if simulator.Left >= simulator.Opposite || simulator.Opposite >= simulator.Right {
		t.Errorf("Left, Opposite, Right = %d, %d, %d", simulator.Left, simulator.Opposite, simulator.Right)
	}
}

// Each player's results by who sat to its left, opposite and right, worked by
// hand for one game.
func TestNeighbourWorkedExample(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	s := seatOf(t, h)
	r := mustReport(t, h)
	// Counted on from Reckoner's seat: reckoner, random, random, random,
	// scores 10, 4, 7, 1, and the seat after Reckoner's wins.
	addGames(t, &r, ruleGame(0, s, [engine.Seats]int{10, 4, 7, 1}, 1))

	type entry struct {
		player   int
		relation simulator.Relation
		other    int
		score    float64
		wins     float64
	}
	want := []entry{
		{0, simulator.Left, 1, 10, 0},
		{0, simulator.Opposite, 1, 10, 0},
		{0, simulator.Right, 1, 10, 0},
		{1, simulator.Left, 0, 1, 0},
		{1, simulator.Left, 1, 5.5, 0.5},
		{1, simulator.Opposite, 0, 7, 0},
		{1, simulator.Opposite, 1, 2.5, 0.5},
		{1, simulator.Right, 0, 4, 1},
		{1, simulator.Right, 1, 4, 0},
	}
	if len(r.Neighbours) != len(want) {
		t.Fatalf("%d neighbours, want %d: %+v", len(r.Neighbours), len(want), r.Neighbours)
	}
	for i, w := range want {
		n := r.Neighbours[i]
		if n.Player != w.player || n.Relation != w.relation || n.Other != w.other {
			t.Errorf("neighbour %d is player %d, %v, other %d; want player %d, %v, other %d", i, n.Player, n.Relation, n.Other, w.player, w.relation, w.other)
			continue
		}
		if n.Score.N() != 1 || n.Wins.N() != 1 {
			t.Errorf("neighbour %d holds %d and %d numbers, want 1", i, n.Score.N(), n.Wins.N())
		}
		if !near(n.Score.Mean(), w.score, 1e-9) || !near(n.Wins.Mean(), w.wins, 1e-9) {
			t.Errorf("neighbour player %d %v other %d: score %v, wins %v; want %v, %v", w.player, w.relation, w.other, n.Score.Mean(), n.Wins.Mean(), w.score, w.wins)
		}
	}
}

// For any players and any games the pairs and neighbours agree with their
// definitions, worked here from each game's seating.
func TestPairsAndNeighboursMatchTheirDefinitions(t *testing.T) {
	t.Parallel()
	specs := []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "a=random"}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]simulator.Player
		for i := range players {
			players[i] = mustPlayer(t, rapid.SampledFrom(specs).Draw(t, "player"))
		}
		h, err := simulator.NewHeader(testBuild, players, 1, rapid.IntRange(1, 50).Draw(t, "games"))
		if err != nil {
			t.Fatal(err)
		}
		seatings := seatingsOf(t, h)
		r := mustReport(t, h)
		games := make([]simulator.Game, h.Games)
		for n := range games {
			games[n].Number = n
			for seat := range engine.Seats {
				games[n].Scores[seat] = rapid.IntRange(0, 40).Draw(t, "score")
			}
			games[n].Winners = rapid.SliceOfNDistinct(rapid.IntRange(0, engine.Seats-1), 1, engine.Seats, rapid.ID[int]).Draw(t, "winners")
			addGames(t, &r, games[n])
		}
		if r.Games != h.Games {
			t.Fatalf("Games = %d, want %d", r.Games, h.Games)
		}
		count := len(r.Standings)

		// Pairs.
		next := 0
		for i := range count {
			for j := i + 1; j < count; j++ {
				if next >= len(r.Pairs) {
					t.Fatalf("pair (%d,%d) is missing", i, j)
				}
				pair := r.Pairs[next]
				next++
				if pair.First != i || pair.Second != j {
					t.Fatalf("pair %d is (%d,%d), want (%d,%d)", next-1, pair.First, pair.Second, i, j)
				}
				var scores, wins []float64
				for n, g := range games {
					var seats [2]int
					var score, win [2]float64
					share := shares(g)
					for seat, p := range seatings[n] {
						for k, who := range [2]int{i, j} {
							if p == who {
								seats[k]++
								score[k] += float64(g.Scores[seat])
								win[k] += share[seat]
							}
						}
					}
					scores = append(scores, score[0]/float64(seats[0])-score[1]/float64(seats[1]))
					wins = append(wins, win[0]/float64(seats[0])-win[1]/float64(seats[1]))
				}
				checkSample(t, fmt.Sprintf("pair (%d,%d) score", i, j), pair.Score, scores)
				checkSample(t, fmt.Sprintf("pair (%d,%d) wins", i, j), pair.Wins, wins)
			}
		}
		if next != len(r.Pairs) {
			t.Fatalf("%d pairs, want %d", len(r.Pairs), next)
		}

		// Neighbours.
		offsets := map[simulator.Relation]int{simulator.Left: 1, simulator.Opposite: 2, simulator.Right: 3}
		var entries int
		for p := range count {
			for _, relation := range []simulator.Relation{simulator.Left, simulator.Opposite, simulator.Right} {
				for q := range count {
					var scores, wins []float64
					for n, g := range games {
						var held int
						var score, win float64
						share := shares(g)
						for seat, who := range seatings[n] {
							if who == p && seatings[n][(seat+offsets[relation])%engine.Seats] == q {
								held++
								score += float64(g.Scores[seat])
								win += share[seat]
							}
						}
						if held > 0 {
							scores = append(scores, score/float64(held))
							wins = append(wins, win/float64(held))
						}
					}
					if len(scores) == 0 {
						continue
					}
					if entries >= len(r.Neighbours) {
						t.Fatalf("neighbour (%d,%v,%d) is missing", p, relation, q)
					}
					n := r.Neighbours[entries]
					entries++
					if n.Player != p || n.Relation != relation || n.Other != q {
						t.Fatalf("neighbour %d is (%d,%v,%d), want (%d,%v,%d)", entries-1, n.Player, n.Relation, n.Other, p, relation, q)
					}
					what := fmt.Sprintf("neighbour (%d,%v,%d)", p, relation, q)
					checkSample(t, what+" score", n.Score, scores)
					checkSample(t, what+" wins", n.Wins, wins)
				}
			}
		}
		if entries != len(r.Neighbours) {
			t.Fatalf("%d neighbours, want %d", len(r.Neighbours), entries)
		}
	})
}

// Over a whole run every seating of the cycle is used equally often.
func TestSeatingsAreUsedEquallyOverAWholeRun(t *testing.T) {
	t.Parallel()
	specs := []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "a=random"}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]simulator.Player
		for i := range players {
			players[i] = mustPlayer(t, rapid.SampledFrom(specs).Draw(t, "player"))
		}
		h, err := simulator.NewHeader(testBuild, players, 1, rapid.IntRange(1, 80).Draw(t, "games"))
		if err != nil {
			t.Fatal(err)
		}
		r := mustReport(t, h)
		for n := range h.Games {
			addGames(t, &r, simulator.Game{Number: n, Scores: [engine.Seats]int{n, 1, 2, 3}, Winners: []int{n % engine.Seats}})
			total := 0
			for _, c := range r.Seatings {
				total += c
			}
			if total != n+1 {
				t.Fatalf("after %d games the seatings count %d", n+1, total)
			}
		}
		if len(r.Seatings) != h.Cycle() {
			t.Fatalf("%d seatings, want the cycle of %d", len(r.Seatings), h.Cycle())
		}
		for i, c := range r.Seatings {
			if c != h.Games/h.Cycle() {
				t.Fatalf("seating %d used for %d games, want %d (counts %v)", i, c, h.Games/h.Cycle(), r.Seatings)
			}
		}
	})
}

// runAll plays a header and returns what Run gives, with the record.
func runAll(t testing.TB, h simulator.Header, workers int) (simulator.Report, simulator.Timing, []byte) {
	t.Helper()
	var buf bytes.Buffer
	report, _, timing, err := simulator.Run(context.Background(), h, &buf, workers)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return report, timing, buf.Bytes()
}

var realLineups = []struct {
	name  string
	specs []string
}{
	{"one reckoner and three random", []string{"reckoner:SampleDeals=0", "random", "random", "random"}},
	{"four labelled copies", []string{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "c=reckoner:SampleDeals=0", "d=reckoner:SampleDeals=0"}},
	{"two and two", []string{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "random", "random"}},
}

// Over a whole cycle a player has another player to its left, opposite and to
// its right in the same number of games.
func TestNeighbourGamesAreBalancedOverACycle(t *testing.T) {
	t.Parallel()
	for _, l := range realLineups[:2] {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 31, 1, l.specs...)
			report, _, _ := runAll(t, h, 4)
			if report.Games != h.Cycle() {
				t.Fatalf("%d games, want one cycle of %d", report.Games, h.Cycle())
			}
			games := map[[2]int]map[simulator.Relation]int{}
			for _, n := range report.Neighbours {
				key := [2]int{n.Player, n.Other}
				if games[key] == nil {
					games[key] = map[simulator.Relation]int{}
				}
				games[key][n.Relation] = n.Score.N()
				if n.Wins.N() != n.Score.N() {
					t.Errorf("player %d, %v, other %d: %d scores and %d win shares", n.Player, n.Relation, n.Other, n.Score.N(), n.Wins.N())
				}
			}
			for key, byRelation := range games {
				left, opposite, right := byRelation[simulator.Left], byRelation[simulator.Opposite], byRelation[simulator.Right]
				if left != opposite || opposite != right {
					t.Errorf("player %d with player %d: games left %d, opposite %d, right %d", key[0], key[1], left, opposite, right)
				}
			}
			if len(games) == 0 {
				t.Error("no neighbours")
			}
		})
	}
}

// The report is the same on any number of workers.
func TestWorkersDoNotChangeTheReport(t *testing.T) {
	t.Parallel()
	for _, l := range realLineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 41, 1, l.specs...)
			if l.name == "one reckoner and three random" {
				h = makeHeader(t, 41, 8, l.specs...)
			}
			one, _, _ := runAll(t, h, 1)
			if one.Games != h.Games {
				t.Fatalf("%d games, want %d", one.Games, h.Games)
			}
			for _, workers := range []int{2, 5} {
				several, _, _ := runAll(t, h, workers)
				if !reflect.DeepEqual(one, several) {
					t.Errorf("the report on %d workers differs from the report on 1:\n%+v\n%+v", workers, several, one)
				}
			}
		})
	}
}

// The report Run gives is the one made by adding the games of its record, read
// back, in order.
func TestRunGivesTheReportOfItsRecordReadBack(t *testing.T) {
	t.Parallel()
	for _, specs := range [][]string{
		{"reckoner:SampleDeals=0", "random", "random", "random"},
		{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"},
		{"random", "random", "random", "random"},
	} {
		t.Run(strings.Join(specs, " "), func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 51, 12, specs...)
			report, _, record := runAll(t, h, 3)

			scanner := bufio.NewScanner(bytes.NewReader(record))
			if !scanner.Scan() {
				t.Fatal("empty record")
			}
			var header simulator.Header
			if err := json.Unmarshal(scanner.Bytes(), &header); err != nil {
				t.Fatal(err)
			}
			read := mustReport(t, header)
			for scanner.Scan() {
				var g simulator.Game
				if err := json.Unmarshal(scanner.Bytes(), &g); err != nil {
					t.Fatal(err)
				}
				addGames(t, &read, g)
			}
			if !reflect.DeepEqual(read, report) {
				t.Errorf("report from the record:\n%+v\nreport from Run:\n%+v", read, report)
			}
		})
	}
}

func printed(t tb, r simulator.Report) string {
	t.Helper()
	var out bytes.Buffer
	if err := r.Print(&out); err != nil {
		t.Fatalf("Print: %v", err)
	}
	return out.String()
}

func someGames(t tb, r *simulator.Report, count int) {
	t.Helper()
	for n := range count {
		addGames(t, r, simulator.Game{
			Number:  n,
			Scores:  [engine.Seats]int{n % 5, (3 * n) % 7, n%4 + 2, 5},
			Winners: []int{n % engine.Seats},
		})
	}
}

// linesWithout returns the lines after the first that name none of the
// players.
func linesWithout(out string, names ...string) []string {
	var kept []string
	for i, line := range strings.Split(out, "\n") {
		if i == 0 || line == "" {
			continue
		}
		named := false
		for _, name := range names {
			named = named || strings.Contains(line, name)
		}
		if !named {
			kept = append(kept, line)
		}
	}
	return kept
}

func anyLineHas(lines []string, parts ...string) bool {
	for _, line := range lines {
		has := true
		for _, part := range parts {
			has = has && strings.Contains(line, part)
		}
		if has {
			return true
		}
	}
	return false
}

// With two or more different players the output has the
// standings, the seatings and the two tables; the wording is not tested, so
// each section is seen by where the players' names appear.
func TestPrintOfAComparison(t *testing.T) {
	t.Parallel()
	const first, second = "zq9=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0"
	h := makeHeader(t, 1, 12, first, second, second, second)
	if h.Games != 12 || h.Cycle() != 4 {
		t.Fatalf("games %d, cycle %d", h.Games, h.Cycle())
	}
	r := mustReport(t, h)
	someGames(t, &r, 12)
	out := printed(t, r)

	if line, _, _ := strings.Cut(out, "\n"); !strings.Contains(line, "12") {
		t.Errorf("the first line %q does not give the 12 games", line)
	}
	for _, name := range []string{first, second} {
		// The standings, then the pairs table; the neighbours are written apart.
		if got := strings.Count(out, name); got < 2 {
			t.Errorf("%q appears %d times, want it in the standings and the pairs:\n%s", name, got, out)
		}
	}
	if !anyLineHas(linesWithout(out, first, second), "4", "3") {
		t.Errorf("no line gives the 4 seatings, each used for 3 games:\n%s", out)
	}
	if strings.Contains(out, "n/a") {
		t.Errorf("a margin is n/a although every sample holds 12 numbers:\n%s", out)
	}
	if strings.Contains(out, "not valid for comparison") {
		t.Errorf("a clean run is marked:\n%s", out)
	}
}

func TestPrintShowsMarginsThatDoNotExistAsNotAvailable(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "zq9=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0")
	r := mustReport(t, h)
	someGames(t, &r, 1)
	if out := printed(t, r); !strings.Contains(out, "n/a") {
		t.Errorf("one game gives no margin, but no n/a is printed:\n%s", out)
	}
}

func TestPrintOfOneDifferentPlayerHasNoComparison(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"zq9=reckoner:SampleDeals=0", "zq9=random"} {
		h := makeHeader(t, 1, 6, name, name, name, name)
		r := mustReport(t, h)
		someGames(t, &r, 6)
		out := printed(t, r)
		if got := strings.Count(out, name); got != 1 {
			t.Errorf("%q appears %d times, want once, in the standings only:\n%s", name, got, out)
		}
		if line, _, _ := strings.Cut(out, "\n"); !strings.Contains(line, "6") {
			t.Errorf("the first line %q does not give the 6 games", line)
		}
		if !anyLineHas(linesWithout(out, name), "1", "6") {
			t.Errorf("no line gives the one seating used for 6 games:\n%s", out)
		}
	}
}

func TestPrintListsEverySeatingCountWhenTheyDiffer(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 12, "zq9=reckoner:SampleDeals=0", "zq9=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0")
	if h.Cycle() != 6 {
		t.Fatalf("cycle %d", h.Cycle())
	}
	names := []string{"zq9=reckoner:SampleDeals=0", "yx8=reckoner:SampleDeals=0"}

	whole := mustReport(t, h)
	someGames(t, &whole, 12)
	if !anyLineHas(linesWithout(printed(t, whole), names...), "6", "2") {
		t.Errorf("no line gives the 6 seatings, each used for 2 games:\n%s", printed(t, whole))
	}

	// Seven games of a cycle of six: the first seating is used twice and the
	// others once.
	partial := mustReport(t, h)
	someGames(t, &partial, 7)
	out := printed(t, partial)
	if !anyLineHas(linesWithout(out, names...), "6", "2", "1") {
		t.Errorf("no line lists the counts 2, 1, 1, 1, 1, 1:\n%s", out)
	}
}

// A run with a faulty move is marked as not valid for comparison.
func TestPrintMarksAFaultyRunOfOnePlayerAndOfSeveral(t *testing.T) {
	t.Parallel()
	const marker = "not valid for comparison"
	for _, specs := range [][]string{
		{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"},
		{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0"},
	} {
		h := makeHeader(t, 1, 6, specs...)
		clean, faulty := mustReport(t, h), mustReport(t, h)
		addGames(t, &clean, simulator.Game{Number: 0, Scores: [engine.Seats]int{1, 2, 3, 4}, Winners: []int{3}})
		addGames(t, &faulty, simulator.Game{Number: 0, Scores: [engine.Seats]int{1, 2, 3, 4}, Winners: []int{3}, Faults: &[engine.Seats]int{0, 1, 0, 0}})
		if strings.Contains(printed(t, clean), marker) {
			t.Errorf("%v: a clean run is marked", specs)
		}
		if !strings.Contains(printed(t, faulty), marker) {
			t.Errorf("%v: a faulty run is not marked", specs)
		}
	}
}
