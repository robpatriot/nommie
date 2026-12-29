package simulator_test

import (
	"bytes"
	"fmt"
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

// For any games, each sample holds what the definitions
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

// Only two runs alike but for one player are the same games with one thing
// changed; a comparison of any others would give false figures.
func TestNewComparisonRefusesRunsThatAreNotAlike(t *testing.T) {
	t.Parallel()
	const first = "a=reckoner:SampleDeals=0 b=reckoner:SampleDeals=0 random random"
	const second = "a=reckoner:SampleDeals=0,SideLength=0.6 b=reckoner:SampleDeals=0 random random"
	otherSeed := specsHeader(t, 12, second)
	otherSeed.Seed++
	otherCommit := specsHeader(t, 12, second)
	otherCommit.Build.Commit = "fedcba"
	for name, h := range map[string]simulator.Header{
		"another seed":       otherSeed,
		"another commit":     otherCommit,
		"another seating":    specsHeader(t, 12, "a=reckoner:SampleDeals=0,SideLength=0.6 b=reckoner:SampleDeals=0 random a=reckoner:SampleDeals=0,SideLength=0.6"),
		"two players differ": specsHeader(t, 12, "a=reckoner:SampleDeals=0,SideLength=0.6 b=reckoner:SampleDeals=0,RuffVoid=0.5 random random"),
	} {
		if _, err := simulator.NewComparison(specsHeader(t, 12, first), h); err == nil {
			t.Errorf("%s: NewComparison returned no error", name)
		}
	}
	mustComparison(t, specsHeader(t, 12, first), specsHeader(t, 12, second))
}

func TestPrintComparisonMarksUnversionedAndFaultyRuns(t *testing.T) {
	t.Parallel()
	const unversioned, faulty = "matches no commit", "not valid"
	a, b := specsHeader(t, 4, "a=reckoner:SampleDeals=0 random random random"), specsHeader(t, 4, "a=random random random random")
	b.Build.Modified = true
	c := mustComparison(t, a, b)
	g := plainGame(0)
	g.Faults = &[engine.Seats]int{0, 0, 0, 2}
	addPair(t, &c, plainGame(0), g)
	out := printedComparison(t, c)
	if !strings.Contains(out, unversioned) || !strings.Contains(out, faulty) {
		t.Errorf("a modified and faulty run is not marked as both:\n%s", out)
	}
	if out := printedComparison(t, printFixture(t)); strings.Contains(out, unversioned) || strings.Contains(out, faulty) {
		t.Errorf("a clean run is marked:\n%s", out)
	}
}

func addPair(t tb, c *simulator.Comparison, first, second simulator.Game) {
	t.Helper()
	if err := c.Add(first, second); err != nil {
		t.Fatalf("Add(game %d): %v", first.Number, err)
	}
}
