package simulator_test

import (
	"bytes"
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/simulator"
)

const worthConvention = "given: the mean chance Reckoner gave a card at the deal of winning a trick, scaled as its bidding scales the hand of a seat that did not choose trump; won: the share that won one."

var worthLineups = [][]string{
	{"reckoner:SampleDeals=0", "random", "random", "random"},
	{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random"},
	{"random", "random", "random", "random"},
}

// worthRun plays a header and returns what Run gives with the record.
func worthRun(t testing.TB, h simulator.Header, workers int) (simulator.Report, simulator.BidTable, []byte) {
	t.Helper()
	var buf bytes.Buffer
	report, bids, _, err := simulator.Run(context.Background(), h, &buf, workers)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return report, bids, buf.Bytes()
}

func worthReplay(ctx context.Context, data []byte, build simulator.Build, workers int) (simulator.Report, simulator.WorthTable, error) {
	rr, err := simulator.OpenRecord(bytes.NewReader(data))
	if err != nil {
		return simulator.Report{}, simulator.WorthTable{}, err
	}
	return simulator.ReplayWorth(ctx, build, rr, workers)
}

func mustWorthReplay(t testing.TB, data []byte, workers int) (simulator.Report, simulator.WorthTable) {
	t.Helper()
	report, table, err := worthReplay(context.Background(), data, testBuild, workers)
	if err != nil {
		t.Fatalf("ReplayWorth on %d workers: %v", workers, err)
	}
	return report, table
}

func worthPrintOf(t testing.TB, r simulator.Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := r.Print(&b); err != nil {
		t.Fatal(err)
	}
	if err := r.PrintNeighbours(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func worthCompare(a, b simulator.WorthCell) int {
	x := [6]int{a.Player, a.Hand, boolInt(a.Chose), int(a.Suit), int(a.Rank), int(a.Length)}
	y := [6]int{b.Player, b.Hand, boolInt(b.Chose), int(b.Suit), int(b.Rank), int(b.Length)}
	return slices.Compare(x[:], y[:])
}

// Criterion 5.
func TestReplayWorthGivesWhatRunGave(t *testing.T) {
	t.Parallel()
	for _, specs := range worthLineups {
		t.Run(strings.Join(specs, " "), func(t *testing.T) {
			t.Parallel()
			h := newHeader(t, 21, 12, specs...)
			report, _, data := worthRun(t, h, 2)
			for _, workers := range []int{1, 3} {
				got, table := mustWorthReplay(t, data, workers)
				if !reflect.DeepEqual(got, report) {
					t.Errorf("%d workers: the report differs from Run's", workers)
				}
				if a, b := worthPrintOf(t, got), worthPrintOf(t, report); a != b {
					t.Errorf("%d workers: report prints\n%s\nwant\n%s", workers, a, b)
				}
				var wantPlayers []simulator.Player
				for _, s := range report.Standings {
					wantPlayers = append(wantPlayers, s.Player)
				}
				if !reflect.DeepEqual(table.Players, wantPlayers) {
					t.Errorf("%d workers: players %+v, want %+v", workers, table.Players, wantPlayers)
				}
			}
		})
	}
}

// Criteria 6, 7, 8 and 9.
func TestWorthTableAddsUpToTheRun(t *testing.T) {
	t.Parallel()
	for _, specs := range worthLineups {
		t.Run(strings.Join(specs, " "), func(t *testing.T) {
			t.Parallel()
			h := newHeader(t, 22, 12, specs...)
			report, bids, data := worthRun(t, h, 3)
			_, table := mustWorthReplay(t, data, 2)
			cells := table.Cells()
			bidCells := bids.Cells()

			for _, c := range cells {
				// Criterion 8.
				if c.Count < 1 || c.Won < 0 || c.Won > c.Count || c.Given < 0 || c.Given > float64(c.Count) {
					t.Fatalf("impossible cell %+v", c)
				}
				if c.Player < 0 || c.Player >= len(table.Players) {
					t.Fatalf("cell %+v names no player", c)
				}
				// Criterion 7.
				if table.Players[c.Player].Kind != ai.Random {
					continue
				}
				t.Fatalf("a random player has a cell: %+v", c)
			}
			if len(report.Standings) != len(table.Players) {
				t.Fatalf("%d standings, %d players", len(report.Standings), len(table.Players))
			}
			reckoners := 0
			for i, p := range table.Players {
				if p.Kind != "reckoner" {
					continue
				}
				reckoners++
				seats := report.Standings[i].Seats

				// Criterion 6: cards dealt, and tricks won.
				count, won := 0, 0
				for _, c := range cells {
					if c.Player == i {
						count += c.Count
						won += c.Won
					}
				}
				bidCount, bidTricks := 0, 0
				for _, c := range bidCells {
					if c.Player == i {
						bidCount += c.Hand * c.Count
						bidTricks += c.Count * c.Tricks
					}
				}
				if count != bidCount {
					t.Errorf("player %d: counts add up to %d, the bid table deals %d cards", i, count, bidCount)
				}
				if want := 184 * seats; count != want {
					t.Errorf("player %d: counts add up to %d, want 184 x %d seats", i, count, seats)
				}
				if won != bidTricks {
					t.Errorf("player %d: won adds up to %d, the bid table's tricks %d", i, won, bidTricks)
				}

				// Criterion 9.
				for hand := 2; hand <= 13; hand++ {
					var n, plain, bidN, bidNoTrump int
					for _, c := range cells {
						if c.Player == i && c.Hand == hand {
							n += c.Count
							if c.Suit == simulator.SuitPlain {
								plain += c.Count
							}
						}
					}
					for _, c := range bidCells {
						if c.Player == i && c.Hand == hand {
							bidN += c.Count
							if !c.Trump {
								bidNoTrump += c.Count
							}
						}
					}
					if n != hand*bidN {
						t.Errorf("player %d hand %d: %d samples, want %d x %d", i, hand, n, hand, bidN)
					}
					if plain != hand*bidNoTrump {
						t.Errorf("player %d hand %d: %d plain samples, want %d x %d", i, hand, plain, hand, bidNoTrump)
					}
				}
			}
			if reckoners == 0 && len(cells) != 0 {
				t.Errorf("a run of no Reckoner gave %d cells", len(cells))
			}
			if reckoners > 0 && len(cells) == 0 {
				t.Error("a run of Reckoners gave no cells")
			}
			for i := 1; i < len(cells); i++ {
				if worthCompare(cells[i-1], cells[i]) >= 0 {
					t.Fatalf("cell %+v is not before %+v", cells[i-1], cells[i])
				}
			}
		})
	}
}

// Criterion 10.
func TestWorthTableDoesNotDependOnWorkers(t *testing.T) {
	t.Parallel()
	h := newHeader(t, 23, 12, "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random")
	_, _, data := worthRun(t, h, 1)
	_, one := mustWorthReplay(t, data, 1)
	if len(one.Cells()) == 0 {
		t.Fatal("no cells")
	}
	for _, workers := range []int{1, 2, 5} {
		_, several := mustWorthReplay(t, data, workers)
		if !reflect.DeepEqual(one.Cells(), several.Cells()) {
			t.Errorf("the table on %d workers differs from the table on 1", workers)
		}
	}
}

// Criterion 11.
func TestReplayWorthRefusesWhatReplayRefuses(t *testing.T) {
	t.Parallel()
	h := newHeader(t, 24, 12, "reckoner:SampleDeals=0", "random", "random", "random")
	_, _, data := worthRun(t, h, 2)
	lines := bidLines(data)

	same := func(t *testing.T, data []byte, build simulator.Build, workers int) {
		t.Helper()
		rr, err := simulator.OpenRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		_, _, want := simulator.Replay(context.Background(), build, rr, workers)
		_, _, got := worthReplay(context.Background(), data, build, workers)
		if want == nil {
			t.Fatal("Replay accepted the record")
		}
		if got == nil {
			t.Fatalf("ReplayWorth accepted what Replay refused with %q", want)
		}
		if got.Error() != want.Error() {
			t.Errorf("ReplayWorth says %q, Replay says %q", got, want)
		}
	}

	t.Run("builds", func(t *testing.T) {
		t.Parallel()
		for _, build := range []simulator.Build{
			{Commit: "other", Go: testBuild.Go, Arch: testBuild.Arch},
			{Commit: testBuild.Commit, Go: "other", Arch: testBuild.Arch},
			{Commit: testBuild.Commit, Go: testBuild.Go, Arch: "other"},
		} {
			same(t, data, build, 1)
			// The build is refused before any game is looked at.
			broken := bidEditGame(t, lines, 3, func(g *simulator.Game) { g.Scores[0]++ })
			same(t, bidJoin(broken), build, 1)
		}
	})
	t.Run("modified build is not compared", func(t *testing.T) {
		t.Parallel()
		modified := testBuild
		modified.Modified = true
		if _, _, err := worthReplay(context.Background(), data, modified, 1); err != nil {
			t.Errorf("a modified build was refused: %v", err)
		}
	})
	t.Run("games", func(t *testing.T) {
		t.Parallel()
		for name, edited := range map[string][]string{
			"score":   bidEditGame(t, lines, 11, func(g *simulator.Game) { g.Scores[0]++ }),
			"winners": bidEditGame(t, lines, 4, func(g *simulator.Game) { g.Winners = []int{0, 1, 2, 3} }),
			"faults":  bidEditGame(t, lines, 11, func(g *simulator.Game) { g.Faults = &[4]int{0, 2, 0, 0} }),
			"missing": lines[:12],
			"extra":   append(slices.Clone(lines), lines[12]),
			"garbage": slices.Concat(lines[:5], []string{"{"}, lines[6:]),
		} {
			for _, workers := range []int{1, 3} {
				_, _, err := worthReplay(context.Background(), bidJoin(edited), testBuild, workers)
				if err == nil {
					t.Errorf("%s, %d workers: no error", name, workers)
				}
			}
			if name == "score" || name == "faults" || name == "missing" {
				same(t, bidJoin(edited), testBuild, 1)
			}
		}
	})
	t.Run("workers", func(t *testing.T) {
		t.Parallel()
		for _, workers := range []int{0, -1} {
			if _, _, err := worthReplay(context.Background(), data, testBuild, workers); err == nil {
				t.Errorf("%d workers: no error", workers)
			}
		}
	})
	t.Run("context", func(t *testing.T) {
		t.Parallel()
		for _, workers := range []int{1, 4} {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, _, err := worthReplay(ctx, data, testBuild, workers); err == nil {
				t.Errorf("%d workers: no error", workers)
			}
		}
	})
}

func worthHeader(t testing.TB) simulator.Header {
	t.Helper()
	return newHeader(t, 1, 12, "a=reckoner", "b=reckoner", "random", "random")
}

// Criterion 12 and 13.
func TestNewWorthTableAddsAndOrdersCells(t *testing.T) {
	t.Parallel()
	h := worthHeader(t)
	cellGen := rapid.Custom(func(t *rapid.T) simulator.WorthCell {
		count := rapid.IntRange(1, 5).Draw(t, "count")
		return simulator.WorthCell{
			Player: rapid.IntRange(0, 2).Draw(t, "player"),
			Hand:   rapid.IntRange(2, 4).Draw(t, "hand"),
			Chose:  rapid.Bool().Draw(t, "chose"),
			Suit:   simulator.SuitKind(rapid.IntRange(0, 2).Draw(t, "suit")),
			Rank:   simulator.RankKind(rapid.IntRange(0, 3).Draw(t, "rank")),
			Length: simulator.LengthBand(rapid.IntRange(0, 2).Draw(t, "length")),
			Count:  count,
			Won:    rapid.IntRange(0, count).Draw(t, "won"),
			// Quarters are exact in binary, so the sums compare exactly.
			Given: float64(rapid.IntRange(0, 4*count).Draw(t, "quarters")) / 4,
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		cells := rapid.SliceOfN(cellGen, 0, 40).Draw(t, "cells")
		table, err := simulator.NewWorthTable(h, cells)
		if err != nil {
			t.Fatal(err)
		}
		want := map[simulator.WorthCell]simulator.WorthCell{}
		for _, c := range cells {
			key := c
			key.Count, key.Won, key.Given = 0, 0, 0
			sum := want[key]
			sum.Count += c.Count
			sum.Won += c.Won
			sum.Given += c.Given
			want[key] = sum
		}
		got := table.Cells()
		if len(got) != len(want) {
			t.Fatalf("%d cells, want %d", len(got), len(want))
		}
		for i, c := range got {
			key := c
			key.Count, key.Won, key.Given = 0, 0, 0
			w := want[key]
			if c.Count != w.Count || c.Won != w.Won || c.Given != w.Given {
				t.Fatalf("cell %+v has sums %d %d %v, want %d %d %v", key, c.Count, c.Won, c.Given, w.Count, w.Won, w.Given)
			}
			if i > 0 && worthCompare(got[i-1], c) >= 0 {
				t.Fatalf("cell %+v is not before %+v", got[i-1], c)
			}
		}
		if len(table.Players) != 3 {
			t.Fatalf("%d players, want 3", len(table.Players))
		}
	})
}

// Criterion 13.
func TestNewWorthTableRefuses(t *testing.T) {
	t.Parallel()
	h := worthHeader(t)
	good := simulator.WorthCell{Player: 1, Hand: 3, Count: 2, Won: 1, Given: 1}
	with := func(change func(c *simulator.WorthCell)) simulator.WorthCell {
		c := good
		change(&c)
		return c
	}
	if _, err := simulator.NewWorthTable(h, []simulator.WorthCell{good}); err != nil {
		t.Fatalf("a good cell was refused: %v", err)
	}
	if _, err := simulator.NewWorthTable(h, nil); err != nil {
		t.Fatalf("no cells were refused: %v", err)
	}
	for name, c := range map[string]simulator.WorthCell{
		"won equal to count":   with(func(c *simulator.WorthCell) { c.Won = c.Count }),
		"won zero":             with(func(c *simulator.WorthCell) { c.Won = 0 }),
		"given zero":           with(func(c *simulator.WorthCell) { c.Given = 0 }),
		"given equal to count": with(func(c *simulator.WorthCell) { c.Given = float64(c.Count) }),
	} {
		if _, err := simulator.NewWorthTable(h, []simulator.WorthCell{c}); err != nil {
			t.Errorf("%s: the cell %+v was refused: %v", name, c, err)
		}
	}
	notPlayable := h
	notPlayable.Games = 3
	if _, err := simulator.NewWorthTable(notPlayable, []simulator.WorthCell{good}); err == nil {
		t.Error("a header of 3 games was accepted")
	}
	if _, err := simulator.NewWorthTable(simulator.Header{}, nil); err == nil {
		t.Error("an empty header was accepted")
	}
	for name, c := range map[string]simulator.WorthCell{
		"player after the last": with(func(c *simulator.WorthCell) { c.Player = 3 }),
		"negative player":       with(func(c *simulator.WorthCell) { c.Player = -1 }),
		"count zero":            with(func(c *simulator.WorthCell) { c.Count, c.Won, c.Given = 0, 0, 0 }),
		"negative count":        with(func(c *simulator.WorthCell) { c.Count = -2; c.Won = 0; c.Given = 0 }),
		"negative won":          with(func(c *simulator.WorthCell) { c.Won = -1 }),
		"won above count":       with(func(c *simulator.WorthCell) { c.Won = 3 }),
		"negative given":        with(func(c *simulator.WorthCell) { c.Given = -0.5 }),
		"given above count":     with(func(c *simulator.WorthCell) { c.Given = 2.5 }),
	} {
		if _, err := simulator.NewWorthTable(h, []simulator.WorthCell{good, c}); err == nil {
			t.Errorf("%s: the cell %+v was accepted", name, c)
		}
	}
}

// Criterion 14.
func TestParseWorthCuts(t *testing.T) {
	t.Parallel()
	ok := []struct {
		in   string
		want []simulator.WorthCut
	}{
		{"", nil},
		{"hand", []simulator.WorthCut{simulator.ByWorthHand}},
		{"chose", []simulator.WorthCut{simulator.ByWorthChose}},
		{"suit", []simulator.WorthCut{simulator.BySuit}},
		{"rank", []simulator.WorthCut{simulator.ByRank}},
		{"length", []simulator.WorthCut{simulator.ByLength}},
		{"length,hand,suit,rank,chose", []simulator.WorthCut{simulator.ByLength, simulator.ByWorthHand, simulator.BySuit, simulator.ByRank, simulator.ByWorthChose}},
	}
	for _, tt := range ok {
		got, err := simulator.ParseWorthCuts(tt.in)
		if err != nil {
			t.Errorf("ParseWorthCuts(%q): %v", tt.in, err)
			continue
		}
		if len(got) != len(tt.want) || (len(got) > 0 && !slices.Equal(got, tt.want)) {
			t.Errorf("ParseWorthCuts(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
	for _, in := range []string{"foo", "hand,foo", "Hand", "hand,hand", "hand,chose,hand", "hand,,chose", ",", "hand,", ",hand", "hand, chose"} {
		if got, err := simulator.ParseWorthCuts(in); err == nil {
			t.Errorf("ParseWorthCuts(%q) = %v, want an error", in, got)
		}
	}
	_, err := simulator.ParseWorthCuts("foo")
	if err == nil {
		t.Fatal("no error for an unknown name")
	}
	for _, name := range []string{"hand", "chose", "suit", "rank", "length"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error %q does not list %q", err, name)
		}
	}
}

func TestWorthKindsPrintTheirWords(t *testing.T) {
	t.Parallel()
	for got, want := range map[string]string{
		simulator.SuitTrump.String():    "trump",
		simulator.SuitSide.String():     "side",
		simulator.SuitPlain.String():    "plain",
		simulator.RankTop.String():      "top",
		simulator.RankSecond.String():   "second",
		simulator.RankThird.String():    "third",
		simulator.RankLow.String():      "low",
		simulator.LengthShort.String():  "1-2",
		simulator.LengthMedium.String(): "3-4",
		simulator.LengthLong.String():   "5+",
		simulator.ByWorthHand.String():  "hand",
		simulator.ByWorthChose.String(): "chose",
		simulator.BySuit.String():       "suit",
		simulator.ByRank.String():       "rank",
		simulator.ByLength.String():     "length",
	} {
		if got != want {
			t.Errorf("String gave %q, want %q", got, want)
		}
	}
	// The order the kinds are declared in.
	suits := []simulator.SuitKind{simulator.SuitTrump, simulator.SuitSide, simulator.SuitPlain}
	ranks := []simulator.RankKind{simulator.RankTop, simulator.RankSecond, simulator.RankThird, simulator.RankLow}
	lengths := []simulator.LengthBand{simulator.LengthShort, simulator.LengthMedium, simulator.LengthLong}
	if !slices.IsSorted(suits) || !slices.IsSorted(ranks) || !slices.IsSorted(lengths) ||
		suits[0] == suits[1] || ranks[0] == ranks[1] || lengths[0] == lengths[1] {
		t.Error("the kinds are not in the order the specification gives")
	}
}

// worthCells is a few cells worked by hand. Player 0 is a=reckoner, 1 is
// b=reckoner and 2 is random, which has none.
func worthCells() []simulator.WorthCell {
	return []simulator.WorthCell{
		// 1.
		{Player: 0, Hand: 3, Chose: true, Suit: simulator.SuitTrump, Rank: simulator.RankTop, Length: simulator.LengthShort, Count: 2, Won: 1, Given: 1.5},
		// 2.
		{Player: 0, Hand: 3, Chose: false, Suit: simulator.SuitSide, Rank: simulator.RankSecond, Length: simulator.LengthMedium, Count: 2, Won: 0, Given: 0.5},
		// 3: the worked example, chances 1, 0.5, 0.25 and 0.25 with 3 won.
		{Player: 0, Hand: 2, Chose: false, Suit: simulator.SuitPlain, Rank: simulator.RankLow, Length: simulator.LengthLong, Count: 4, Won: 3, Given: 2},
		// 4.
		{Player: 1, Hand: 12, Chose: true, Suit: simulator.SuitTrump, Rank: simulator.RankTop, Length: simulator.LengthLong, Count: 1, Won: 1, Given: 0.75},
		// 5.
		{Player: 0, Hand: 3, Chose: false, Suit: simulator.SuitSide, Rank: simulator.RankSecond, Length: simulator.LengthShort, Count: 2, Won: 1, Given: 1.1},
	}
}

var worthSpace = regexp.MustCompile(`\s+`)

func worthTableOf(t testing.TB, cells []simulator.WorthCell) simulator.WorthTable {
	t.Helper()
	table, err := simulator.NewWorthTable(worthHeader(t), cells)
	if err != nil {
		t.Fatalf("NewWorthTable: %v", err)
	}
	return table
}

// worthPrinted returns the first line, the rows with their white space made
// one space, and the raw lines after the first.
func worthPrinted(t testing.TB, table simulator.WorthTable, o simulator.WorthPrint) (string, []string, []string) {
	t.Helper()
	var out bytes.Buffer
	if err := table.Print(&out, o); err != nil {
		t.Fatalf("Print: %v", err)
	}
	lines := bidLines(out.Bytes())
	rows := make([]string, 0, len(lines))
	for _, line := range lines[1:] {
		rows = append(rows, worthSpace.ReplaceAllString(strings.TrimSpace(line), " "))
	}
	return lines[0], rows, lines[1:]
}

// Criterion 15.
func TestWorthTablePrintsTheWorkedExample(t *testing.T) {
	t.Parallel()
	table := worthTableOf(t, worthCells()[2:3])
	convention, rows, _ := worthPrinted(t, table, simulator.WorthPrint{})
	if convention != worthConvention {
		t.Errorf("the first line is %q, want %q", convention, worthConvention)
	}
	want := []string{"player n given won diff", "a=reckoner 4 0.500 0.750 +0.250"}
	if !slices.Equal(rows, want) {
		t.Errorf("rows\n%q\nwant\n%q", rows, want)
	}
}

// Criteria 15 and 16, worked by hand from worthCells.
func TestWorthTablePrintsRowsGroupedAndOrdered(t *testing.T) {
	t.Parallel()
	table := worthTableOf(t, worthCells())
	const head = "n given won diff"
	cut := func(cs ...simulator.WorthCut) []simulator.WorthCut { return cs }
	const (
		hand   = simulator.ByWorthHand
		chose  = simulator.ByWorthChose
		suit   = simulator.BySuit
		rank   = simulator.ByRank
		length = simulator.ByLength
	)
	tests := []struct {
		name  string
		print simulator.WorthPrint
		want  []string
	}{
		{"no cut", simulator.WorthPrint{}, []string{
			"player " + head,
			"a=reckoner 10 0.510 0.500 -0.010",
			"b=reckoner 1 0.750 1.000 +0.250",
		}},
		{"hand", simulator.WorthPrint{Cuts: cut(hand)}, []string{
			"player hand " + head,
			"a=reckoner 2 4 0.500 0.750 +0.250",
			"a=reckoner 3 6 0.517 0.333 -0.183",
			"b=reckoner 12 1 0.750 1.000 +0.250",
		}},
		{"chose", simulator.WorthPrint{Cuts: cut(chose)}, []string{
			"player chose " + head,
			"a=reckoner yes 2 0.750 0.500 -0.250",
			"a=reckoner no 8 0.450 0.500 +0.050",
			"b=reckoner yes 1 0.750 1.000 +0.250",
		}},
		{"suit", simulator.WorthPrint{Cuts: cut(suit)}, []string{
			"player suit " + head,
			"a=reckoner trump 2 0.750 0.500 -0.250",
			"a=reckoner side 4 0.400 0.250 -0.150",
			"a=reckoner plain 4 0.500 0.750 +0.250",
			"b=reckoner trump 1 0.750 1.000 +0.250",
		}},
		{"rank", simulator.WorthPrint{Cuts: cut(rank)}, []string{
			"player rank " + head,
			"a=reckoner top 2 0.750 0.500 -0.250",
			"a=reckoner second 4 0.400 0.250 -0.150",
			"a=reckoner low 4 0.500 0.750 +0.250",
			"b=reckoner top 1 0.750 1.000 +0.250",
		}},
		{"length", simulator.WorthPrint{Cuts: cut(length), Player: "a=reckoner"}, []string{
			"player length " + head,
			"a=reckoner 1-2 4 0.650 0.500 -0.150",
			"a=reckoner 3-4 2 0.250 0.000 -0.250",
			"a=reckoner 5+ 4 0.500 0.750 +0.250",
		}},
		{"chose then length", simulator.WorthPrint{Cuts: cut(chose, length), Player: "a=reckoner"}, []string{
			"player chose length " + head,
			"a=reckoner yes 1-2 2 0.750 0.500 -0.250",
			"a=reckoner no 1-2 2 0.550 0.500 -0.050",
			"a=reckoner no 3-4 2 0.250 0.000 -0.250",
			"a=reckoner no 5+ 4 0.500 0.750 +0.250",
		}},
		{"length then chose", simulator.WorthPrint{Cuts: cut(length, chose), Player: "a=reckoner"}, []string{
			"player length chose " + head,
			"a=reckoner 1-2 yes 2 0.750 0.500 -0.250",
			"a=reckoner 1-2 no 2 0.550 0.500 -0.050",
			"a=reckoner 3-4 no 2 0.250 0.000 -0.250",
			"a=reckoner 5+ no 4 0.500 0.750 +0.250",
		}},
		{"the second player alone", simulator.WorthPrint{Player: "b=reckoner"}, []string{
			"player " + head,
			"b=reckoner 1 0.750 1.000 +0.250",
		}},
		{"hands 3 to 12 pooled", simulator.WorthPrint{MinHand: 3, MaxHand: 12}, []string{
			"player " + head,
			"a=reckoner 6 0.517 0.333 -0.183",
			"b=reckoner 1 0.750 1.000 +0.250",
		}},
		{"hands 3 to 12 with the hand cut", simulator.WorthPrint{Cuts: cut(hand), MinHand: 3, MaxHand: 12}, []string{
			"player hand " + head,
			"a=reckoner 3 6 0.517 0.333 -0.183",
			"b=reckoner 12 1 0.750 1.000 +0.250",
		}},
		{"one hand size", simulator.WorthPrint{MinHand: 2, MaxHand: 2}, []string{
			"player " + head,
			"a=reckoner 4 0.500 0.750 +0.250",
		}},
		{"hands 2 to 13 keep all", simulator.WorthPrint{Cuts: cut(chose), MinHand: 2, MaxHand: 13, Player: "a=reckoner"}, []string{
			"player chose " + head,
			"a=reckoner yes 2 0.750 0.500 -0.250",
			"a=reckoner no 8 0.450 0.500 +0.050",
		}},
		{"every cut", simulator.WorthPrint{Cuts: cut(hand, chose, suit, rank, length), Player: "b=reckoner"}, []string{
			"player hand chose suit rank length " + head,
			"b=reckoner 12 yes trump top 5+ 1 0.750 1.000 +0.250",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			convention, rows, raw := worthPrinted(t, table, tt.print)
			if convention != worthConvention {
				t.Errorf("the first line is %q", convention)
			}
			if !slices.Equal(rows, tt.want) {
				t.Errorf("rows\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(tt.want, "\n"))
			}
			for _, line := range raw {
				if len(line) != len(raw[0]) {
					t.Errorf("the lines differ in width, so they are not aligned:\n%s", strings.Join(raw, "\n"))
					break
				}
			}
		})
	}
}

// Criterion 15: diff is worked out from the means before they are rounded.
func TestWorthTableDiffIsFromUnroundedMeans(t *testing.T) {
	t.Parallel()
	// The means are 0.0004 and 0.0006, which print as 0.000 and 0.001; their
	// difference is 0.0002, which prints as +0.000.
	cells := []simulator.WorthCell{{Player: 0, Hand: 2, Count: 10000, Won: 6, Given: 4}}
	_, rows, _ := worthPrinted(t, worthTableOf(t, cells), simulator.WorthPrint{})
	want := []string{"player n given won diff", "a=reckoner 10000 0.000 0.001 +0.000"}
	if !slices.Equal(rows, want) {
		t.Errorf("rows\n%q\nwant\n%q", rows, want)
	}
}

// Criterion 15: columns are aligned right.
func TestWorthTableAlignsColumnsRight(t *testing.T) {
	t.Parallel()
	_, _, raw := worthPrinted(t, worthTableOf(t, worthCells()), simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByWorthHand}})
	token := regexp.MustCompile(`\S+`)
	ends := map[int]bool{}
	for _, line := range raw {
		loc := token.FindAllStringIndex(line, -1)
		ends[loc[0][1]] = true
	}
	if len(ends) != 1 {
		t.Errorf("the player cells end at %d different columns:\n%s", len(ends), strings.Join(raw, "\n"))
	}
}

// Criterion 15: with no samples there is no row.
func TestWorthTablePrintsNoRowForAnEmptyTable(t *testing.T) {
	t.Parallel()
	_, rows, _ := worthPrinted(t, worthTableOf(t, nil), simulator.WorthPrint{})
	if want := []string{"player n given won diff"}; !slices.Equal(rows, want) {
		t.Errorf("rows %q, want %q", rows, want)
	}
}

// Criterion 16.
func TestWorthTablePrintRefuses(t *testing.T) {
	t.Parallel()
	table := worthTableOf(t, worthCells())
	var out bytes.Buffer
	err := table.Print(&out, simulator.WorthPrint{Player: "nobody"})
	if err == nil {
		t.Fatal("an unknown player was accepted")
	}
	for _, name := range []string{"a=reckoner", "b=reckoner", "random"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error %q does not list %q", err, name)
		}
	}
	if err := table.Print(&out, simulator.WorthPrint{MinHand: 5, MaxHand: 3}); err == nil {
		t.Error("MinHand above MaxHand was accepted")
	}
}
