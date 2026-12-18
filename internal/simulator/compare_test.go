package simulator_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

func mustComparison(t tb, first, second simulator.Header) simulator.Comparison {
	t.Helper()
	c, err := simulator.NewComparison(first, second)
	if err != nil {
		t.Fatalf("NewComparison: %v", err)
	}
	return c
}

func specsHeader(t tb, games int, specs string) simulator.Header {
	t.Helper()
	return makeHeader(t, 1, games, strings.Fields(specs)...)
}

func printedComparison(t tb, c simulator.Comparison) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Print(&out); err != nil {
		t.Fatalf("Print: %v", err)
	}
	return out.String()
}

func addPair(t tb, c *simulator.Comparison, first, second simulator.Game) {
	t.Helper()
	if err := c.Add(first, second); err != nil {
		t.Fatalf("Add(game %d): %v", first.Number, err)
	}
}

// Criteria 6 and 8.
func TestNewComparisonSucceeds(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, first, second string }{
		{"one player changed in kind", "a=reckoner:SampleDeals=0 random random random", "a=random random random random"},
		{"changed player in two seats", "a=reckoner:SampleDeals=0 a=reckoner:SampleDeals=0 random random", "a=reckoner:SampleDeals=0,SideLength=0.6 a=reckoner:SampleDeals=0,SideLength=0.6 random random"},
		{"labels differ", "a=reckoner:SampleDeals=0 random random random", "b=reckoner:SampleDeals=0,SideLength=0.6 random random random"},
		{"a setting changed", "a=reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0,SideLength=0.6 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := simulator.NewComparison(specsHeader(t, 4, tt.first), specsHeader(t, 4, tt.second))
			if err != nil {
				t.Fatal(err)
			}
			if c.Games != 0 {
				t.Errorf("a new comparison holds %d games", c.Games)
			}
		})
	}
}

func TestNewComparisonIgnoresModified(t *testing.T) {
	t.Parallel()
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	b.Build.Modified = true
	c, err := simulator.NewComparison(a, b)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Unversioned {
		t.Error("Unversioned is false although a run is modified")
	}
}

// Criterion 7.
func TestNewComparisonRefuses(t *testing.T) {
	t.Parallel()
	base := func() (simulator.Header, simulator.Header) {
		return specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	}
	tests := []struct {
		name   string
		change func(a, b *simulator.Header)
		text   string
	}{
		{"first fails its check", func(a, b *simulator.Header) { a.Format = "nommie-simulator/0" }, "first run: "},
		{"second fails its check", func(a, b *simulator.Header) { b.Games = 3 }, "second run: "},
		{"first checked before second", func(a, b *simulator.Header) {
			a.Games = 3
			b.Games = 3
		}, "first run: "},
		{"checks before seeds", func(a, b *simulator.Header) {
			a.Games = 3
			b.Seed = 2
		}, "first run: "},
		{"seeds differ", func(a, b *simulator.Header) { b.Seed = 2 }, "seeds differ"},
		{"games differ", func(a, b *simulator.Header) { b.Games = 8 }, "numbers of games differ"},
		{"seeds before games", func(a, b *simulator.Header) {
			b.Seed = 2
			b.Games = 8
		}, "seeds differ"},
		{"commits differ", func(a, b *simulator.Header) { b.Build.Commit = "fedcba" }, "commits differ"},
		{"Go versions differ", func(a, b *simulator.Header) { b.Build.Go = "other" }, "Go versions differ"},
		{"processors differ", func(a, b *simulator.Header) { b.Build.Arch = "other" }, "processor types differ"},
		{"games before commits", func(a, b *simulator.Header) {
			b.Games = 8
			b.Build.Commit = "fedcba"
		}, "numbers of games differ"},
		{"commits before Go", func(a, b *simulator.Header) {
			b.Build.Commit = "fedcba"
			b.Build.Go = "other"
		}, "commits differ"},
		{"Go before processor", func(a, b *simulator.Header) {
			b.Build.Go = "other"
			b.Build.Arch = "other"
		}, "Go versions differ"},
		{"builds before seating", func(a, b *simulator.Header) {
			*b = specsHeader(t, 4, "random a=reckoner:SampleDeals=0 random random")
			b.Build.Arch = "other"
		}, "processor types differ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a, b := base()
			tt.change(&a, &b)
			c, err := simulator.NewComparison(a, b)
			if err == nil {
				t.Fatalf("NewComparison succeeded: %+v", c)
			}
			if !strings.Contains(err.Error(), tt.text) {
				t.Errorf("error %q does not contain %q", err, tt.text)
			}
		})
	}

	pairs := []struct{ name, first, second, text string }{
		{"one player against two", "reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0", "seating patterns differ"},
		{"same players in another order", "a=reckoner:SampleDeals=0 random random random", "random a=reckoner:SampleDeals=0 random random", "seating patterns differ"},
		{"seating before no player differs", "a=reckoner:SampleDeals=0 random random random", "random a=reckoner:SampleDeals=0 random random", "seating patterns differ"},
		{"a header against itself", "a=reckoner:SampleDeals=0 random random random", "a=reckoner:SampleDeals=0 random random random", "no player differs"},
		{"labels only", "a=reckoner:SampleDeals=0 random random random", "b=reckoner:SampleDeals=0 random random random", "no player differs"},
		{"two players differ", "a=reckoner:SampleDeals=0 b=reckoner:SampleDeals=0 random random", "a=reckoner:SampleDeals=0,SideLength=0.6 b=reckoner:SampleDeals=0,RuffVoid=0.5 random random", "more than one player differs"},
	}
	for _, tt := range pairs {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := simulator.NewComparison(specsHeader(t, 4, tt.first), specsHeader(t, 4, tt.second))
			if err == nil {
				t.Fatal("NewComparison succeeded")
			}
			if !strings.Contains(err.Error(), tt.text) {
				t.Errorf("error %q does not contain %q", err, tt.text)
			}
		})
	}
}

// Criterion 10.
func TestComparisonPlayers(t *testing.T) {
	t.Parallel()
	t.Run("changed player named first", func(t *testing.T) {
		t.Parallel()
		c := mustComparison(t, specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random"))
		if len(c.Players) != 2 {
			t.Fatalf("%d players", len(c.Players))
		}
		if c.Players[0].First.Kind != "reckoner" || c.Players[0].Second.Kind != "random" || !c.Players[0].Changed {
			t.Errorf("first entry %+v", c.Players[0])
		}
		if c.Players[1].First.Kind != "random" || c.Players[1].Second.Kind != "random" || c.Players[1].Changed {
			t.Errorf("second entry %+v", c.Players[1])
		}
	})
	t.Run("changed player named second comes first", func(t *testing.T) {
		t.Parallel()
		c := mustComparison(t, specsHeader(t, 4, "random a=reckoner:SampleDeals=0 random random"), specsHeader(t, 4, "random a=reckoner:SampleDeals=0,SideLength=0.6 random random"))
		if len(c.Players) != 2 {
			t.Fatalf("%d players", len(c.Players))
		}
		if !reflect.DeepEqual(c.Players[0].First, mustPlayer(t, "a=reckoner:SampleDeals=0")) ||
			!reflect.DeepEqual(c.Players[0].Second, mustPlayer(t, "a=reckoner:SampleDeals=0,SideLength=0.6")) || !c.Players[0].Changed {
			t.Errorf("first entry %+v", c.Players[0])
		}
		if c.Players[1].First.Kind != "random" || c.Players[1].Changed {
			t.Errorf("second entry %+v", c.Players[1])
		}
	})
	t.Run("others in the order first named", func(t *testing.T) {
		t.Parallel()
		c := mustComparison(t,
			specsHeader(t, 12, "random reckoner:SampleDeals=0,RuffVoid=0.5 a=reckoner:SampleDeals=0 reckoner:SampleDeals=0,RuffVoid=0.5"),
			specsHeader(t, 12, "random reckoner:SampleDeals=0,RuffVoid=0.5 a=random reckoner:SampleDeals=0,RuffVoid=0.5"))
		if len(c.Players) != 3 {
			t.Fatalf("%d players", len(c.Players))
		}
		wantFirst := []simulator.Player{mustPlayer(t, "a=reckoner:SampleDeals=0"), mustPlayer(t, "random"), mustPlayer(t, "reckoner:SampleDeals=0,RuffVoid=0.5")}
		for i, p := range c.Players {
			if !reflect.DeepEqual(p.First, wantFirst[i]) {
				t.Errorf("entry %d first run player %+v, want %+v", i, p.First, wantFirst[i])
			}
			if p.Changed != (i == 0) {
				t.Errorf("entry %d Changed = %v", i, p.Changed)
			}
		}
	})
}

// Criterion 11.
func TestComparisonAddRefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	g := func(n int, w ...int) simulator.Game {
		return simulator.Game{Number: n, Scores: [engine.Seats]int{4, 3, 2, 1}, Winners: w}
	}
	twin := func(games int) simulator.Comparison {
		c := mustComparison(t, a, b)
		for n := range games {
			addPair(t, &c, g(n, 0), g(n, 1))
		}
		return c
	}
	tests := []struct {
		name          string
		added         int
		first, second simulator.Game
	}{
		{"first repeats a number", 1, g(0, 0), g(1, 0)},
		{"second repeats a number", 1, g(1, 0), g(0, 0)},
		{"first ahead", 1, g(2, 0), g(1, 0)},
		{"second ahead", 1, g(1, 0), g(2, 0)},
		{"negative number", 1, g(-1, 0), g(-1, 0)},
		{"no winners in first", 1, g(1), g(1, 0)},
		{"no winners in second", 1, g(1, 0), g(1)},
		{"five winners", 1, g(1, 0, 1, 2, 3, 0), g(1, 0)},
		{"seat 4", 1, g(1, 0), g(1, 4)},
		{"seat -1", 1, g(1, -1), g(1, 0)},
		{"a seat twice", 1, g(1, 2, 2), g(1, 0)},
		{"beyond the run", 4, g(4, 0), g(4, 0)},
		{"beyond the run in the second only", 4, g(3, 0), g(4, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, untouched := twin(tt.added), twin(tt.added)
			if err := got.Add(tt.first, tt.second); err == nil {
				t.Fatal("Add returned no error")
			}
			if !reflect.DeepEqual(got, untouched) {
				t.Errorf("a refused pair changed the comparison:\n%+v\nwas\n%+v", got, untouched)
			}
			if tt.added < 4 {
				if err := got.Add(g(tt.added, 0), g(tt.added, 0)); err != nil {
					t.Errorf("the next pair was refused after a refused one: %v", err)
				}
			}
		})
	}
}

// Criterion 12, the worked example.
func TestComparisonWorkedExample(t *testing.T) {
	t.Parallel()
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	if s := seatOf(t, a); s != 0 {
		t.Fatalf("the changed player holds seat %d in game 0, the example needs 0", s)
	}
	c := mustComparison(t, a, b)
	addPair(t, &c,
		simulator.Game{Number: 0, Scores: [engine.Seats]int{50, 40, 30, 20}, Winners: []int{0}},
		simulator.Game{Number: 0, Scores: [engine.Seats]int{35, 45, 30, 20}, Winners: []int{1}})
	if c.Games != 1 {
		t.Errorf("Games = %d", c.Games)
	}
	changed, other := c.Players[0], c.Players[1]
	checkSample(t, "changed FirstScore", changed.FirstScore, []float64{50})
	checkSample(t, "changed SecondScore", changed.SecondScore, []float64{35})
	checkSample(t, "changed Score", changed.Score, []float64{-15})
	checkSample(t, "changed FirstWins", changed.FirstWins, []float64{1})
	checkSample(t, "changed SecondWins", changed.SecondWins, []float64{0})
	checkSample(t, "changed Wins", changed.Wins, []float64{-1})
	checkSample(t, "other FirstScore", other.FirstScore, []float64{30})
	checkSample(t, "other SecondScore", other.SecondScore, []float64{95.0 / 3})
	checkSample(t, "other Score", other.Score, []float64{5.0 / 3})
	checkSample(t, "other FirstWins", other.FirstWins, []float64{0})
	checkSample(t, "other SecondWins", other.SecondWins, []float64{1.0 / 3})
	checkSample(t, "other Wins", other.Wins, []float64{1.0 / 3})
}

// Criteria 12 and 13: for any games, each sample holds what the definitions
// give, worked from the seating the report itself uses.
func TestComparisonMatchesItsDefinitions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		first, second string
		changed       int // index among the first run's different players
	}{
		{"a=reckoner:SampleDeals=0 random random random", "a=random random random random", 0},
		{"a=reckoner:SampleDeals=0 a=reckoner:SampleDeals=0 random random", "a=reckoner:SampleDeals=0,SideLength=0.6 a=reckoner:SampleDeals=0,SideLength=0.6 random random", 0},
		{"random a=reckoner:SampleDeals=0 random random", "random a=reckoner:SampleDeals=0,SideLength=0.6 random random", 1},
		{"reckoner:SampleDeals=0 random reckoner:SampleDeals=0,RuffVoid=0.5 random", "reckoner:SampleDeals=0 reckoner:SampleDeals=0,SideLength=0.6 reckoner:SampleDeals=0,RuffVoid=0.5 reckoner:SampleDeals=0,SideLength=0.6", 1},
		{"a=reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0,SideLength=0.6 reckoner:SampleDeals=0 reckoner:SampleDeals=0 reckoner:SampleDeals=0", 0},
	}
	rapid.Check(t, func(t *rapid.T) {
		tc := rapid.SampledFrom(cases).Draw(t, "case")
		a, b := specsHeader(t, 1, tc.first), specsHeader(t, 1, tc.second)
		if a.Games != b.Games {
			t.Fatalf("games differ: %d and %d", a.Games, b.Games)
		}
		cycles := rapid.IntRange(1, 3).Draw(t, "cycles")
		a, b = specsHeader(t, a.Games*cycles, tc.first), specsHeader(t, a.Games*cycles, tc.second)
		seatings := seatingsOf(t, a)
		c := mustComparison(t, a, b)

		game := func(n int) simulator.Game {
			g := simulator.Game{Number: n}
			for seat := range engine.Seats {
				g.Scores[seat] = rapid.IntRange(0, 40).Draw(t, "score")
			}
			g.Winners = rapid.SliceOfNDistinct(rapid.IntRange(0, engine.Seats-1), 1, engine.Seats, rapid.ID[int]).Draw(t, "winners")
			if rapid.Bool().Draw(t, "faulty") {
				f := [engine.Seats]int{}
				for seat := range f {
					f[seat] = rapid.IntRange(0, 3).Draw(t, "faults")
				}
				g.Faults = &f
			}
			return g
		}
		distinctCount := 0
		for _, row := range seatings {
			for _, p := range row {
				distinctCount = max(distinctCount, p+1)
			}
		}
		if len(c.Players) != distinctCount {
			t.Fatalf("%d players, want %d", len(c.Players), distinctCount)
		}
		// order[i] is the entry of Players for the first run's player i.
		order := []int{tc.changed}
		for i := range distinctCount {
			if i != tc.changed {
				order = append(order, i)
			}
		}
		entryOf := make([]int, distinctCount)
		for at, i := range order {
			entryOf[i] = at
		}

		type series struct{ fs, ss, fw, sw, s, w []float64 }
		got := make([]series, distinctCount)
		faults := make([][2]int, distinctCount)
		for n := range a.Games {
			g1, g2 := game(n), game(n)
			addPair(t, &c, g1, g2)
			s1, s2 := shares(g1), shares(g2)
			for p := range distinctCount {
				var seats int
				var sc1, sc2, w1, w2 float64
				for seat, who := range seatings[n] {
					if who != p {
						continue
					}
					seats++
					sc1 += float64(g1.Scores[seat])
					sc2 += float64(g2.Scores[seat])
					w1 += s1[seat]
					w2 += s2[seat]
					if g1.Faults != nil {
						faults[p][0] += g1.Faults[seat]
					}
					if g2.Faults != nil {
						faults[p][1] += g2.Faults[seat]
					}
				}
				k := float64(seats)
				sr := &got[p]
				sr.fs = append(sr.fs, sc1/k)
				sr.ss = append(sr.ss, sc2/k)
				sr.fw = append(sr.fw, w1/k)
				sr.sw = append(sr.sw, w2/k)
				sr.s = append(sr.s, sc2/k-sc1/k)
				sr.w = append(sr.w, w2/k-w1/k)
			}
		}
		if c.Games != a.Games {
			t.Fatalf("Games = %d, want %d", c.Games, a.Games)
		}
		for p := range distinctCount {
			entry := c.Players[entryOf[p]]
			what := fmt.Sprintf("player %d", p)
			checkSample(t, what+" FirstScore", entry.FirstScore, got[p].fs)
			checkSample(t, what+" SecondScore", entry.SecondScore, got[p].ss)
			checkSample(t, what+" FirstWins", entry.FirstWins, got[p].fw)
			checkSample(t, what+" SecondWins", entry.SecondWins, got[p].sw)
			checkSample(t, what+" Score", entry.Score, got[p].s)
			checkSample(t, what+" Wins", entry.Wins, got[p].w)
			if entry.FirstFaults != faults[p][0] || entry.SecondFaults != faults[p][1] {
				t.Fatalf("%s faults %d and %d, want %d and %d", what, entry.FirstFaults, entry.SecondFaults, faults[p][0], faults[p][1])
			}
		}
	})
}

// Criteria 14 and 15.
func TestComparisonFromRecordsMatchesDirectAdds(t *testing.T) {
	t.Parallel()
	a := specsHeader(t, 8, "a=reckoner:SampleDeals=0 random random random")
	b := specsHeader(t, 8, "a=random random random random")
	reportA, _, recordA := runAll(t, a, 2)
	reportB, _, recordB := runAll(t, b, 2)

	ra, err := simulator.OpenRecord(bytes.NewReader(recordA))
	if err != nil {
		t.Fatal(err)
	}
	rb, err := simulator.OpenRecord(bytes.NewReader(recordB))
	if err != nil {
		t.Fatal(err)
	}
	fromFiles := mustComparison(t, ra.Header(), rb.Header())
	for {
		g1, err1 := ra.Next()
		g2, err2 := rb.Next()
		if err1 == io.EOF && err2 == io.EOF {
			break
		}
		if err1 != nil || err2 != nil {
			t.Fatalf("read: %v, %v", err1, err2)
		}
		addPair(t, &fromFiles, g1, g2)
	}

	direct := mustComparison(t, a, b)
	for n := range a.Games {
		g1, err := simulator.Play(a, n)
		if err != nil {
			t.Fatal(err)
		}
		g2, err := simulator.Play(b, n)
		if err != nil {
			t.Fatal(err)
		}
		addPair(t, &direct, g1, g2)
	}
	if !reflect.DeepEqual(fromFiles, direct) {
		t.Errorf("comparison from records:\n%+v\nfrom Play:\n%+v", fromFiles, direct)
	}

	// Criterion 15.
	for _, run := range []struct {
		report simulator.Report
		pick   func(p simulator.Compared) (simulator.Player, simulator.Sample, simulator.Sample)
	}{
		{reportA, func(p simulator.Compared) (simulator.Player, simulator.Sample, simulator.Sample) {
			return p.First, p.FirstScore, p.FirstWins
		}},
		{reportB, func(p simulator.Compared) (simulator.Player, simulator.Sample, simulator.Sample) {
			return p.Second, p.SecondScore, p.SecondWins
		}},
	} {
		for _, p := range direct.Players {
			player, score, wins := run.pick(p)
			found := false
			for _, s := range run.report.Standings {
				if !reflect.DeepEqual(s.Player, player) {
					continue
				}
				found = true
				if !near(score.Mean(), float64(s.Score)/float64(s.Seats), 1e-9) {
					t.Errorf("%s: mean score %v, report %v", player.Name, score.Mean(), float64(s.Score)/float64(s.Seats))
				}
				if !near(wins.Mean(), s.Wins/float64(s.Seats), 1e-9) {
					t.Errorf("%s: mean wins %v, report %v", player.Name, wins.Mean(), s.Wins/float64(s.Seats))
				}
			}
			if !found {
				t.Errorf("no standing for %+v", player)
			}
		}
	}
}

// fixture for the printed comparison: four games, the changed player (reckoner)
// holding each seat once.
func printFixture(t tb) simulator.Comparison {
	t.Helper()
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	seatings := seatingsOf(t, a)
	c := mustComparison(t, a, b)
	for n := range 4 {
		var s int
		for seat, p := range seatings[n] {
			if p == 0 {
				s = seat
			}
		}
		addPair(t, &c,
			ruleGame(n, s, [engine.Seats]int{10 + n, 4, 7, 1}, 0),
			ruleGame(n, s, [engine.Seats]int{6, 8, 7, 1}, 1))
	}
	return c
}

func indexAfter(t *testing.T, line string, from int, part string) int {
	t.Helper()
	i := strings.Index(line[from:], part)
	if i < 0 {
		t.Fatalf("%q not found after position %d of %q", part, from, line)
	}
	return from + i + len(part)
}

// Criterion 16.
func TestPrintComparison(t *testing.T) {
	t.Parallel()
	c := printFixture(t)
	out := printedComparison(t, c)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	if lines[0] != "4 games; seed 1" {
		t.Errorf("first line %q", lines[0])
	}
	if want := "Differences are the second run less the first: a positive one favours the second. Margins are 95%."; strings.TrimSpace(lines[1]) != want {
		t.Errorf("second line %q, want %q", lines[1], want)
	}
	pos := 0
	for _, h := range []string{"first", "second", "changed", "score 1", "score 2", "difference", "margin", "deviation", "wins 1", "wins 2", "difference", "margin"} {
		pos = indexAfter(t, lines[2], pos, h)
	}

	rows := [2][]string{strings.Fields(lines[3]), strings.Fields(lines[4])}
	names := [2][2]string{{c.Players[0].First.Name, c.Players[0].Second.Name}, {c.Players[1].First.Name, c.Players[1].Second.Name}}
	// The changed player: scores 11.5 and 6, wins 100% and 0%.
	want0 := []string{names[0][0], names[0][1], "*", "11.50", "6.00", "-5.50"}
	if got := rows[0]; len(got) != 12 || !reflect.DeepEqual(got[:6], want0) {
		t.Fatalf("changed row %q", rows[0])
	} else {
		if !strings.HasPrefix(got[6], "±") || got[7] != "1.29" {
			t.Errorf("margin and deviation %q %q", got[6], got[7])
		}
		if !reflect.DeepEqual(got[8:11], []string{"100.0%", "0.0%", "-100.0%"}) || !strings.HasPrefix(got[11], "±") || !strings.HasSuffix(got[11], "%") {
			t.Errorf("wins columns %q", got[8:])
		}
	}
	// The others: scores 4 and 16/3, wins 0% and 33.3%.
	want1 := []string{names[1][0], names[1][1], "4.00", "5.33", "+1.33"}
	if got := rows[1]; len(got) != 11 || !reflect.DeepEqual(got[:5], want1) {
		t.Fatalf("other row %q", rows[1])
	} else {
		if !strings.HasPrefix(got[5], "±") || got[6] != "0.00" {
			t.Errorf("margin and deviation %q %q", got[5], got[6])
		}
		if !reflect.DeepEqual(got[7:10], []string{"0.0%", "33.3%", "+33.3%"}) || !strings.HasPrefix(got[10], "±") {
			t.Errorf("wins columns %q", got[7:])
		}
	}
	if strings.Contains(out, "n/a") || strings.Contains(out, "faulty") || strings.Contains(out, "Built from") {
		t.Errorf("a clean run is marked:\n%s", out)
	}
}

func TestPrintComparisonOfOneGameHasNoMargins(t *testing.T) {
	t.Parallel()
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	c := mustComparison(t, a, b)
	addPair(t, &c, plainGame(0), plainGame(0))
	out := printedComparison(t, c)
	if got := strings.Count(out, "n/a"); got != 4 {
		t.Errorf("%d margins n/a, want 4 (two rows, two margins):\n%s", got, out)
	}
	if lines := strings.Split(out, "\n"); lines[0] != "1 games; seed 1" {
		t.Errorf("first line %q", lines[0])
	}
}

// Criterion 17.
func TestPrintMarksUnversionedAndFaultyRuns(t *testing.T) {
	t.Parallel()
	const unversioned = "Built from code that matches no commit: these runs cannot be tied to a version."
	const faulty = "A player made faulty moves: this comparison is not valid."
	base := func() (simulator.Header, simulator.Header) {
		return specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	}
	run := func(a, b simulator.Header, faults1, faults2 *[engine.Seats]int) (simulator.Comparison, string) {
		c := mustComparison(t, a, b)
		g1, g2 := plainGame(0), plainGame(0)
		g1.Faults, g2.Faults = faults1, faults2
		addPair(t, &c, g1, g2)
		return c, printedComparison(t, c)
	}
	firstLine := func(out string) string { l, _, _ := strings.Cut(out, "\n"); return strings.TrimSpace(l) }
	lastLine := func(out string) string {
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		return strings.TrimSpace(lines[len(lines)-1])
	}

	a, b := base()
	if c, out := run(a, b, nil, nil); c.Unversioned || firstLine(out) == unversioned || lastLine(out) == faulty {
		t.Errorf("a clean run is marked:\n%s", out)
	}
	a, b = base()
	a.Build.Modified = true
	if c, out := run(a, b, nil, nil); !c.Unversioned || firstLine(out) != unversioned {
		t.Errorf("modified first run: Unversioned %v, output:\n%s", c.Unversioned, out)
	}
	a, b = base()
	b.Build.Modified = true
	if c, out := run(a, b, nil, nil); !c.Unversioned || firstLine(out) != unversioned {
		t.Errorf("modified second run: Unversioned %v, output:\n%s", c.Unversioned, out)
	}
	a, b = base()
	a.Build.Commit, b.Build.Commit = "", ""
	if c, out := run(a, b, nil, nil); !c.Unversioned || firstLine(out) != unversioned {
		t.Errorf("empty commit: Unversioned %v, output:\n%s", c.Unversioned, out)
	}
	a, b = base()
	if _, out := run(a, b, &[engine.Seats]int{0, 1, 0, 0}, nil); lastLine(out) != faulty {
		t.Errorf("faults in the first run:\n%s", out)
	}
	a, b = base()
	if _, out := run(a, b, nil, &[engine.Seats]int{0, 0, 0, 2}); lastLine(out) != faulty {
		t.Errorf("faults in the second run:\n%s", out)
	}
	a, b = base()
	a.Build.Modified = true
	if _, out := run(a, b, &[engine.Seats]int{1, 0, 0, 0}, nil); firstLine(out) != unversioned || lastLine(out) != faulty {
		t.Errorf("modified and faulty:\n%s", out)
	}
}

type failingWriter struct {
	after  int // writes that succeed
	writes int
	err    error
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.writes >= w.after {
		return 0, w.err
	}
	w.writes++
	return len(p), nil
}

// Criterion 18.
func TestPrintReturnsTheWritersError(t *testing.T) {
	t.Parallel()
	faultyFixture := func() simulator.Comparison {
		a := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random")
		b := specsHeader(t, 4, "a=random random random random")
		c := mustComparison(t, a, b)
		g := plainGame(0)
		g.Faults = &[engine.Seats]int{1, 0, 0, 0}
		addPair(t, &c, g, plainGame(0))
		return c
	}
	for name, c := range map[string]simulator.Comparison{"clean": printFixture(t), "faulty": faultyFixture()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			counter := &failingWriter{after: 1 << 30}
			if err := c.Print(counter); err != nil {
				t.Fatal(err)
			}
			if counter.writes == 0 {
				t.Fatal("Print wrote nothing")
			}
			boom := errors.New("boom")
			for after := range counter.writes {
				w := &failingWriter{after: after, err: boom}
				if err := c.Print(w); !errors.Is(err, boom) {
					t.Errorf("writer failing from write %d: Print returned %v", after, err)
				}
			}
		})
	}
}
