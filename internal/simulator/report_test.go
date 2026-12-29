package simulator_test

import (
	"bytes"
	"fmt"
	"math"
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
}
