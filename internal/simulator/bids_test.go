package simulator_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

const bidConvention = "high: the bid was more than the tricks won; low: fewer. lost: points short of making the bid, the bid plus 10 less the round's score."

const bidColumns = "n made high 1 high 2 high 3+ low 1 low 2 low 3+ mean bid mean tricks lost"

// bidRun plays a header and returns what Run gives, with the record.
func bidRun(t testing.TB, h simulator.Header, workers int) (simulator.Report, simulator.BidTable, []byte) {
	t.Helper()
	var buf bytes.Buffer
	report, table, _, err := simulator.Run(context.Background(), h, &buf, workers)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return report, table, buf.Bytes()
}

func bidReplay(t testing.TB, h simulator.Header, data []byte, workers int) (simulator.Report, simulator.BidTable, error) {
	t.Helper()
	rr, err := simulator.OpenRecord(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenRecord: %v", err)
	}
	return simulator.Replay(context.Background(), h.Build, rr, workers)
}

func bidTotal(cells []simulator.BidCell, keep func(simulator.BidCell) bool, weight func(simulator.BidCell) int) int {
	total := 0
	for _, c := range cells {
		if keep(c) {
			total += c.Count * weight(c)
		}
	}
	return total
}

func always(simulator.BidCell) bool { return true }
func one(simulator.BidCell) int     { return 1 }

// Criteria 1 and 2.
func TestRunCountsEveryBidOfEveryRound(t *testing.T) {
	t.Parallel()
	lineups := [][]string{
		{"reckoner:SampleDeals=0", "random", "random", "random"},
		{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random"},
	}
	for _, specs := range lineups {
		t.Run(strings.Join(specs, " "), func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 3, 12, specs...)
			report, table, data := bidRun(t, h, 3)
			cells := table.Cells()
			g := h.Games

			if len(table.Players) != len(report.Standings) {
				t.Fatalf("%d players in the table, %d standings", len(table.Players), len(report.Standings))
			}
			for i, s := range report.Standings {
				if table.Players[i].Name != s.Player.Name {
					t.Errorf("table player %d is %q, standing is %q", i, table.Players[i].Name, s.Player.Name)
				}
				// Criterion 1.
				got := bidTotal(cells, func(c simulator.BidCell) bool { return c.Player == i }, one)
				if want := 26 * s.Seats; got != want {
					t.Errorf("player %d: cells add up to %d, want 26 x %d seats = %d", i, got, s.Seats, want)
				}
			}

			// Criterion 2.
			for p := 1; p <= engine.Seats; p++ {
				got := bidTotal(cells, func(c simulator.BidCell) bool { return c.Position == p }, one)
				if got != 26*g {
					t.Errorf("position %d: %d samples, want %d", p, got, 26*g)
				}
			}
			if got := bidTotal(cells, func(c simulator.BidCell) bool { return c.Chose }, one); got != 26*g {
				t.Errorf("chose true: %d samples, want %d", got, 26*g)
			}
			if got, want := bidTotal(cells, always, func(c simulator.BidCell) int { return c.Tricks }), 184*g; got != want {
				t.Errorf("count x tricks = %d, want %d", got, want)
			}
			noTrump := bidTotal(cells, func(c simulator.BidCell) bool { return !c.Trump }, one)
			noTrumpChose := bidTotal(cells, func(c simulator.BidCell) bool { return !c.Trump && c.Chose }, one)
			if noTrump != 4*noTrumpChose {
				t.Errorf("trump false: %d samples; with chose true %d; want 4 times", noTrump, noTrumpChose)
			}
			if noTrump == 0 {
				t.Log("no round was played without trumps in this run")
			}

			// The score identity against the record's game lines.
			rr, err := simulator.OpenRecord(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			games, err := readAll(rr)
			if !errors.Is(err, io.EOF) {
				t.Fatalf("reading the record: %v", err)
			}
			var recorded int
			for _, game := range games {
				for _, s := range game.Scores {
					recorded += s
				}
			}
			scored := bidTotal(cells, always, func(c simulator.BidCell) int {
				if c.Tricks == c.Bid {
					return c.Tricks + 10
				}
				return c.Tricks
			})
			if recorded != scored {
				t.Errorf("the record's scores add up to %d, the cells score %d", recorded, scored)
			}

			for _, c := range cells {
				if c.Count < 1 || c.Hand < 2 || c.Hand > 13 || c.Position < 1 || c.Position > 4 ||
					c.Bid < 0 || c.Tricks < 0 || c.Tricks > c.Hand || c.Player < 0 || c.Player >= len(table.Players) {
					t.Fatalf("impossible cell %+v", c)
				}
			}
		})
	}
}

// Criterion 17, on the table a run returns.
func TestRunCellsAreInAscendingOrder(t *testing.T) {
	t.Parallel()
	_, table, _ := bidRun(t, makeHeader(t, 4, 4, "reckoner:SampleDeals=0", "random", "random", "random"), 1)
	cells := table.Cells()
	if len(cells) == 0 {
		t.Fatal("no cells")
	}
	for i := 1; i < len(cells); i++ {
		if bidCompare(cells[i-1], cells[i]) >= 0 {
			t.Fatalf("cell %+v is not before %+v", cells[i-1], cells[i])
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// bidCompare orders cells by player, hand, position, chose, trump, bid and
// tricks, false first.
func bidCompare(a, b simulator.BidCell) int {
	x := [7]int{a.Player, a.Hand, a.Position, boolInt(a.Chose), boolInt(a.Trump), a.Bid, a.Tricks}
	y := [7]int{b.Player, b.Hand, b.Position, boolInt(b.Chose), boolInt(b.Trump), b.Bid, b.Tricks}
	return slices.Compare(x[:], y[:])
}

// Criterion 5.
func TestBidTableDoesNotDependOnWorkers(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 5, 12, "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random")
	_, one, _ := bidRun(t, h, 1)
	_, again, _ := bidRun(t, h, 1)
	if !reflect.DeepEqual(one.Cells(), again.Cells()) {
		t.Error("the same header gave two tables")
	}
	for _, workers := range []int{2, 5} {
		_, several, _ := bidRun(t, h, workers)
		if !reflect.DeepEqual(one.Cells(), several.Cells()) {
			t.Errorf("the table on %d workers differs from the table on 1", workers)
		}
	}
}

type bidFailWriter struct{}

func (bidFailWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// Criterion 6.
func TestRunThatEndsEarlyReturnsNoTable(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 6, 8, "reckoner:SampleDeals=0", "random", "random", "random")

	t.Run("interrupted", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, table, _, err := simulator.Run(ctx, h, io.Discard, 2)
		if err == nil {
			t.Fatal("Run returned no error")
		}
		if n := len(table.Cells()); n != 0 {
			t.Errorf("the table holds %d cells", n)
		}
	})
	t.Run("failed write", func(t *testing.T) {
		t.Parallel()
		_, table, _, err := simulator.Run(context.Background(), h, bidFailWriter{}, 2)
		if err == nil {
			t.Fatal("Run returned no error")
		}
		if n := len(table.Cells()); n != 0 {
			t.Errorf("the table holds %d cells", n)
		}
	})
}

// Criterion 7.
func TestReplayGivesWhatRunGave(t *testing.T) {
	t.Parallel()
	for _, specs := range [][]string{
		{"reckoner:SampleDeals=0", "random", "random", "random"},
		{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random"},
		{"random", "random", "random", "random"},
	} {
		t.Run(strings.Join(specs, " "), func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 7, 12, specs...)
			report, table, data := bidRun(t, h, 2)
			for _, workers := range []int{1, 3} {
				gotReport, gotTable, err := bidReplay(t, h, data, workers)
				if err != nil {
					t.Fatalf("Replay on %d workers: %v", workers, err)
				}
				if gotReport.Games != report.Games {
					t.Errorf("%d workers: %d games, want %d", workers, gotReport.Games, report.Games)
				}
				if a, b := printed(t, gotReport), printed(t, report); a != b {
					t.Errorf("%d workers: report prints\n%s\nwant\n%s", workers, a, b)
				}
				var a, b bytes.Buffer
				_ = gotReport.PrintNeighbours(&a)
				_ = report.PrintNeighbours(&b)
				if a.String() != b.String() {
					t.Errorf("%d workers: neighbours print\n%s\nwant\n%s", workers, a.String(), b.String())
				}
				if !reflect.DeepEqual(gotTable.Cells(), table.Cells()) {
					t.Errorf("%d workers: the table differs from Run's", workers)
				}
			}
		})
	}
}

// bidLines splits a record into its lines, without the final empty one.
func bidLines(data []byte) []string {
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func bidJoin(lines []string) []byte {
	return []byte(strings.Join(lines, "\n") + "\n")
}

func bidEditGame(t testing.TB, lines []string, n int, edit func(g *simulator.Game)) []string {
	t.Helper()
	out := slices.Clone(lines)
	var g simulator.Game
	if err := jsonUnmarshal(lines[1+n], &g); err != nil {
		t.Fatal(err)
	}
	edit(&g)
	out[1+n] = recordJSON(t, g)
	return out
}

// Criterion 8.
func TestReplayRefusesWhatDoesNotReplayAsRecorded(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 8, 12, "reckoner:SampleDeals=0", "random", "random", "random")
	_, _, data := bidRun(t, h, 2)
	lines := bidLines(data)
	if len(lines) != 13 {
		t.Fatalf("%d lines", len(lines))
	}
	if _, _, err := bidReplay(t, h, data, 2); err != nil {
		t.Fatalf("the untouched record is refused: %v", err)
	}

	tests := []struct {
		name  string
		lines []string
		named string
	}{
		{"one score altered", bidEditGame(t, lines, 11, func(g *simulator.Game) { g.Scores[0]++ }), "game 11"},
		{"winners altered", bidEditGame(t, lines, 11, func(g *simulator.Game) {
			if len(g.Winners) == 1 {
				g.Winners = []int{(g.Winners[0] + 1) % engine.Seats}
			} else {
				g.Winners = g.Winners[:1]
			}
		}), "game 11"},
		{"a fault added", bidEditGame(t, lines, 11, func(g *simulator.Game) { g.Faults = &[engine.Seats]int{1, 0, 0, 0} }), "game 11"},
		{"last game line removed", lines[:12], "game 11"},
		{"a game line removed from the middle", slices.Concat(lines[:6], lines[7:]), "game 5"},
		{"a game more than the header counts", append(slices.Clone(lines), recordJSON(t, plainGame(12))), "game 12"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, workers := range []int{1, 3} {
				_, _, err := bidReplay(t, h, bidJoin(tt.lines), workers)
				if err == nil {
					t.Fatalf("%d workers: Replay returned no error", workers)
				}
				if !strings.Contains(err.Error(), tt.named) {
					t.Errorf("%d workers: the error %q does not name %s", workers, err, tt.named)
				}
			}
		})
	}
}

// Criterion 9.
func TestReplayRefusesAnotherBuild(t *testing.T) {
	t.Parallel()
	build := simulator.Build{Commit: "aaaa1111", Go: "v1.0.0", Arch: "x86"}
	var players [engine.Seats]simulator.Player
	for i, spec := range []string{"reckoner:SampleDeals=0", "random", "random", "random"} {
		players[i] = mustPlayer(t, spec)
	}
	h, err := simulator.NewHeader(build, players, 9, 4)
	if err != nil {
		t.Fatal(err)
	}
	_, _, data := bidRun(t, h, 1)

	tests := []struct {
		name  string
		build simulator.Build
		field string
		both  [2]string
	}{
		{"commit", simulator.Build{Commit: "bbbb2222", Go: build.Go, Arch: build.Arch}, "commit", [2]string{"aaaa1111", "bbbb2222"}},
		{"go", simulator.Build{Commit: build.Commit, Go: "v2.0.0", Arch: build.Arch}, "go", [2]string{"v1.0.0", "v2.0.0"}},
		{"arch", simulator.Build{Commit: build.Commit, Go: build.Go, Arch: "arm"}, "arch", [2]string{"x86", "arm"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rr, err := simulator.OpenRecord(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = simulator.Replay(context.Background(), tt.build, rr, 1)
			if err == nil {
				t.Fatal("Replay returned no error")
			}
			for _, part := range append([]string{tt.field}, tt.both[:]...) {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("the error %q does not hold %q", err, part)
				}
			}
		})
	}

	t.Run("modified is not compared", func(t *testing.T) {
		t.Parallel()
		modified := build
		modified.Modified = true
		rr, err := simulator.OpenRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := simulator.Replay(context.Background(), modified, rr, 1); err != nil {
			t.Errorf("a modified build was refused: %v", err)
		}

		hm, err := simulator.NewHeader(modified, players, 9, 4)
		if err != nil {
			t.Fatal(err)
		}
		_, _, kept := bidRun(t, hm, 1)
		rr, err = simulator.OpenRecord(bytes.NewReader(kept))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := simulator.Replay(context.Background(), build, rr, 1); err != nil {
			t.Errorf("a record from modified code was refused: %v", err)
		}
	})
}

// Criterion 10.
func TestReplayStopsWhenTheContextIsDone(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 10, 12, "reckoner:SampleDeals=0", "random", "random", "random")
	_, _, data := bidRun(t, h, 1)
	for _, workers := range []int{1, 4} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rr, err := simulator.OpenRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := simulator.Replay(ctx, h.Build, rr, workers); err == nil {
			t.Errorf("%d workers: Replay returned no error", workers)
		}
	}
}

// bidWorked builds the table of a header with the given cells.
func bidWorked(t testing.TB, cells []simulator.BidCell) simulator.BidTable {
	t.Helper()
	h := makeHeader(t, 1, 4, "reckoner", "random", "random", "random")
	table, err := simulator.NewBidTable(h, cells)
	if err != nil {
		t.Fatalf("NewBidTable: %v", err)
	}
	return table
}

var bidSpace = regexp.MustCompile(`\s+`)

// bidPrinted prints a table and returns its convention line and its rows with
// the white space between cells made one space, with the raw lines.
func bidPrinted(t testing.TB, table simulator.BidTable, o simulator.BidPrint) (string, []string, []string) {
	t.Helper()
	var out bytes.Buffer
	if err := table.Print(&out, o); err != nil {
		t.Fatalf("Print: %v", err)
	}
	lines := bidLines(out.Bytes())
	if len(lines) < 2 {
		t.Fatalf("Print wrote %d lines:\n%s", len(lines), out.String())
	}
	rows := make([]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		rows = append(rows, bidSpace.ReplaceAllString(strings.TrimSpace(line), " "))
	}
	return lines[0], rows, lines[1:]
}

// bidGroups is a few cells worked by hand: two players, and for the first
// player hands 2 and 3, a bid made, bids too high and one too low.
func bidGroups() []simulator.BidCell {
	return []simulator.BidCell{
		// A.
		{Player: 0, Hand: 3, Position: 1, Chose: false, Trump: true, Bid: 1, Tricks: 1, Count: 2},
		// B.
		{Player: 0, Hand: 3, Position: 2, Chose: true, Trump: true, Bid: 2, Tricks: 0, Count: 1},
		// C.
		{Player: 0, Hand: 2, Position: 1, Chose: true, Trump: false, Bid: 1, Tricks: 2, Count: 1},
		// D.
		{Player: 0, Hand: 2, Position: 4, Chose: false, Trump: false, Bid: 1, Tricks: 1, Count: 3},
		// E.
		{Player: 1, Hand: 3, Position: 3, Chose: false, Trump: true, Bid: 0, Tricks: 0, Count: 4},
	}
}

// Criteria 11 and 15.
func TestBidTablePrintsTheWorkedExample(t *testing.T) {
	t.Parallel()
	var cells []simulator.BidCell
	for tricks, count := range map[int]int{3: 50, 2: 20, 1: 10, 0: 5, 4: 10, 5: 4, 7: 1} {
		cells = append(cells, simulator.BidCell{Player: 0, Hand: 7, Position: 2, Chose: false, Trump: true, Bid: 3, Tricks: tricks, Count: count})
	}
	convention, rows, raw := bidPrinted(t, bidWorked(t, cells), simulator.BidPrint{})
	if convention != bidConvention {
		t.Errorf("the first line is %q, want %q", convention, bidConvention)
	}
	want := []string{
		"player " + bidColumns,
		"reckoner 100 50.0% 20.0% 10.0% 5.0% 10.0% 4.0% 1.0% 3.00 2.67 5.33",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("rows\n%q\nwant\n%q", rows, want)
	}
	if len(raw[0]) != len(raw[1]) {
		t.Errorf("the lines differ in width, so they are not aligned:\n%s\n%s", raw[0], raw[1])
	}
}

// Criteria 11, 12, 13 and 14, worked by hand from the cells of bidGroups.
func TestBidTablePrintsRowsGroupedAndOrdered(t *testing.T) {
	t.Parallel()
	table := bidWorked(t, bidGroups())

	tests := []struct {
		name  string
		print simulator.BidPrint
		want  []string
	}{
		{"no cut", simulator.BidPrint{}, []string{
			"player " + bidColumns,
			"reckoner 7 71.4% 0.0% 14.3% 0.0% 14.3% 0.0% 0.0% 1.14 1.00 3.00",
			"random 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
		{"hand", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByHand}}, []string{
			"player hand " + bidColumns,
			"reckoner 2 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"reckoner 3 3 66.7% 0.0% 33.3% 0.0% 0.0% 0.0% 0.0% 1.33 0.67 4.00",
			"random 3 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
		{"position", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByPosition}}, []string{
			"player position " + bidColumns,
			"reckoner 1 3 66.7% 0.0% 0.0% 0.0% 33.3% 0.0% 0.0% 1.00 1.33 3.00",
			"reckoner 2 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner 4 3 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"random 3 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
		{"chose", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByChose}}, []string{
			"player chose " + bidColumns,
			"reckoner yes 2 0.0% 0.0% 50.0% 0.0% 50.0% 0.0% 0.0% 1.50 1.00 10.50",
			"reckoner no 5 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"random no 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
		{"trump", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByTrump}}, []string{
			"player trump " + bidColumns,
			"reckoner suit 3 66.7% 0.0% 33.3% 0.0% 0.0% 0.0% 0.0% 1.33 0.67 4.00",
			"reckoner none 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"random suit 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
		{"chose then hand, one player", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByChose, simulator.ByHand}, Player: "reckoner"}, []string{
			"player chose hand " + bidColumns,
			"reckoner yes 2 1 0.0% 0.0% 0.0% 0.0% 100.0% 0.0% 0.0% 1.00 2.00 9.00",
			"reckoner yes 3 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner no 2 3 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"reckoner no 3 2 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
		}},
		{"each bid, one player", simulator.BidPrint{EachBid: true, Player: "reckoner"}, []string{
			"player bid " + bidColumns,
			"reckoner 1 6 83.3% 0.0% 0.0% 0.0% 16.7% 0.0% 0.0% 1.00 1.17 1.50",
			"reckoner 2 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner all 7 71.4% 0.0% 14.3% 0.0% 14.3% 0.0% 0.0% 1.14 1.00 3.00",
		}},
		{"hand and each bid, one player", simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByHand}, EachBid: true, Player: "reckoner"}, []string{
			"player hand bid " + bidColumns,
			"reckoner 2 1 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"reckoner 2 all 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"reckoner 3 1 2 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"reckoner 3 2 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner 3 all 3 66.7% 0.0% 33.3% 0.0% 0.0% 0.0% 0.0% 1.33 0.67 4.00",
		}},
		{"the second player alone", simulator.BidPrint{Player: "random"}, []string{
			"player " + bidColumns,
			"random 4 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.00 0.00 0.00",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			convention, rows, raw := bidPrinted(t, table, tt.print)
			if convention != bidConvention {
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

// Columns are aligned right: the cells of the player column end together
// whatever the length of the names.
func TestBidTableAlignsColumnsRight(t *testing.T) {
	t.Parallel()
	_, _, raw := bidPrinted(t, bidWorked(t, bidGroups()), simulator.BidPrint{})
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

// Criterion 14.
func TestBidTablePrintRefusesAPlayerOfNoRun(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	err := bidWorked(t, bidGroups()).Print(&out, simulator.BidPrint{Player: "nobody"})
	if err == nil {
		t.Fatal("Print returned no error")
	}
	for _, name := range []string{"reckoner", "random"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error %q does not list %q", err, name)
		}
	}
	if out.Len() != 0 {
		t.Errorf("Print wrote %q", out.String())
	}
}

// Criterion 14: the name is the player's name as first named.
func TestBidTablePlayerIsFoundByName(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 12, "a=reckoner", "b=reckoner", "reckoner", "reckoner:SideLength=0.6")
	cells := []simulator.BidCell{
		{Player: 0, Hand: 4, Position: 1, Bid: 1, Tricks: 1, Count: 1},
		{Player: 1, Hand: 4, Position: 1, Bid: 1, Tricks: 1, Count: 2},
	}
	table, err := simulator.NewBidTable(h, cells)
	if err != nil {
		t.Fatal(err)
	}
	_, rows, _ := bidPrinted(t, table, simulator.BidPrint{Player: "b=reckoner"})
	if len(rows) != 2 || !strings.HasPrefix(rows[1], "b=reckoner 2 ") {
		t.Errorf("rows %q", rows)
	}
}

// Criterion 16.
func TestParseBidCuts(t *testing.T) {
	t.Parallel()
	ok := []struct {
		in   string
		want []simulator.BidCut
	}{
		{"", nil},
		{"hand", []simulator.BidCut{simulator.ByHand}},
		{"position", []simulator.BidCut{simulator.ByPosition}},
		{"chose", []simulator.BidCut{simulator.ByChose}},
		{"trump", []simulator.BidCut{simulator.ByTrump}},
		{"hand,chose", []simulator.BidCut{simulator.ByHand, simulator.ByChose}},
		{"trump,position,chose,hand", []simulator.BidCut{simulator.ByTrump, simulator.ByPosition, simulator.ByChose, simulator.ByHand}},
	}
	for _, tt := range ok {
		got, err := simulator.ParseBidCuts(tt.in)
		if err != nil {
			t.Errorf("ParseBidCuts(%q): %v", tt.in, err)
			continue
		}
		if len(got) != len(tt.want) || (len(got) > 0 && !slices.Equal(got, tt.want)) {
			t.Errorf("ParseBidCuts(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}

	bad := []struct{ in, item string }{
		{"foo", "foo"},
		{"hand,foo", "foo"},
		{"Hand", "Hand"},
		{"hand,hand", "hand"},
		{"hand,chose,hand", "hand"},
		{"hand, chose", " chose"},
		{"hand,,chose", ""},
		{",", ""},
		{"hand,", ""},
		{",hand", ""},
	}
	for _, tt := range bad {
		got, err := simulator.ParseBidCuts(tt.in)
		if err == nil {
			t.Errorf("ParseBidCuts(%q) = %v, want an error", tt.in, got)
			continue
		}
		if !strings.Contains(err.Error(), tt.item) {
			t.Errorf("ParseBidCuts(%q): the error %q does not name %q", tt.in, err, tt.item)
		}
	}
}

// Criterion 17.
func TestNewBidTableRefuses(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner", "random", "random", "random")
	good := simulator.BidCell{Player: 1, Hand: 3, Position: 1, Bid: 1, Tricks: 1, Count: 1}
	with := func(change func(c *simulator.BidCell)) simulator.BidCell {
		c := good
		change(&c)
		return c
	}
	bad := simulator.Header{}
	notPlayable := h
	notPlayable.Games = 3
	if _, err := simulator.NewBidTable(h, []simulator.BidCell{good}); err != nil {
		t.Fatalf("a good cell was refused: %v", err)
	}
	if _, err := simulator.NewBidTable(h, nil); err != nil {
		t.Fatalf("no cells were refused: %v", err)
	}
	if _, err := simulator.NewBidTable(notPlayable, []simulator.BidCell{good}); err == nil {
		t.Error("a header of 3 games was accepted")
	}
	if _, err := simulator.NewBidTable(bad, nil); err == nil {
		t.Error("an empty header was accepted")
	}
	for name, c := range map[string]simulator.BidCell{
		"player after the last":  with(func(c *simulator.BidCell) { c.Player = 2 }),
		"negative player":        with(func(c *simulator.BidCell) { c.Player = -1 }),
		"count zero":             with(func(c *simulator.BidCell) { c.Count = 0 }),
		"negative count":         with(func(c *simulator.BidCell) { c.Count = -2 }),
		"bad cell among good":    with(func(c *simulator.BidCell) { c.Count = 0 }),
		"player of a copy slot":  with(func(c *simulator.BidCell) { c.Player = 4 }),
		"large negative players": with(func(c *simulator.BidCell) { c.Player = -100 }),
	} {
		if _, err := simulator.NewBidTable(h, []simulator.BidCell{good, c}); err == nil {
			t.Errorf("%s: the cell %+v was accepted", name, c)
		}
	}
}

// Criterion 17: equal cells are added, and Cells is in ascending order.
func TestNewBidTableAddsAndOrdersCells(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 4, "reckoner", "random", "random", "random")
	cellGen := rapid.Custom(func(t *rapid.T) simulator.BidCell {
		return simulator.BidCell{
			Player:   rapid.IntRange(0, 1).Draw(t, "player"),
			Hand:     rapid.IntRange(2, 4).Draw(t, "hand"),
			Position: rapid.IntRange(1, 4).Draw(t, "position"),
			Chose:    rapid.Bool().Draw(t, "chose"),
			Trump:    rapid.Bool().Draw(t, "trump"),
			Bid:      rapid.IntRange(0, 2).Draw(t, "bid"),
			Tricks:   rapid.IntRange(0, 2).Draw(t, "tricks"),
			Count:    rapid.IntRange(1, 5).Draw(t, "count"),
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		cells := rapid.SliceOfN(cellGen, 0, 40).Draw(t, "cells")
		table, err := simulator.NewBidTable(h, cells)
		if err != nil {
			t.Fatal(err)
		}
		sums := map[simulator.BidCell]int{}
		for _, c := range cells {
			key := c
			key.Count = 0
			sums[key] += c.Count
		}
		got := table.Cells()
		if len(got) != len(sums) {
			t.Fatalf("%d cells, want %d", len(got), len(sums))
		}
		for i, c := range got {
			key := c
			key.Count = 0
			if sums[key] != c.Count {
				t.Fatalf("cell %+v has count %d, want %d", key, c.Count, sums[key])
			}
			if i > 0 && bidCompare(got[i-1], c) >= 0 {
				t.Fatalf("cell %+v is not before %+v", got[i-1], c)
			}
		}
		if len(table.Players) != 2 {
			t.Fatalf("%d players, want 2", len(table.Players))
		}
	})
}

// Criterion 18.
func TestPrintNeighboursIsApartFromPrint(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 1, 12, "zq9=reckoner", "yx8=reckoner", "yx8=reckoner", "yx8=reckoner")
	r := mustReport(t, h)
	someGames(t, &r, 12)

	var neighbours bytes.Buffer
	if err := r.PrintNeighbours(&neighbours); err != nil {
		t.Fatal(err)
	}
	text := neighbours.String()
	if text == "" {
		t.Fatal("PrintNeighbours wrote nothing for two different players")
	}
	if strings.HasPrefix(text, "\n") {
		t.Errorf("PrintNeighbours begins with a blank line: %q", text)
	}
	if out := printed(t, r); strings.Contains(out, text) {
		t.Errorf("Print still writes the neighbours:\n%s", out)
	}
	// Every combination the report holds shows in the neighbours' table, as a
	// row for each of them besides the sentence.
	if got, min := len(strings.Split(strings.TrimSpace(text), "\n")), len(r.Neighbours); got < min {
		t.Errorf("%d lines for %d neighbours", got, min)
	}

	one := makeHeader(t, 1, 6, "zq9=reckoner", "zq9=reckoner", "zq9=reckoner", "zq9=reckoner")
	solo := mustReport(t, one)
	someGames(t, &solo, 6)
	var none bytes.Buffer
	if err := solo.PrintNeighbours(&none); err != nil {
		t.Fatal(err)
	}
	if none.Len() != 0 {
		t.Errorf("a run of one different player wrote %q", none.String())
	}
}

func jsonUnmarshal(s string, v any) error {
	return json.Unmarshal([]byte(s), v)
}
