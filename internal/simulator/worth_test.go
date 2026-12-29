package simulator_test

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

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

// The cards and tricks of the table add up to those of the run, which the
// table of bids counts apart, and only a Reckoner has any.
func TestWorthTableAddsUpToTheRun(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 22, 12, "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random")
	report, bids, data := runAll(t, h, 3)
	replay := func(workers int) simulator.WorthTable {
		rr, err := simulator.OpenRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		got, table, err := simulator.ReplayWorth(context.Background(), testBuild, rr, workers)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, report) {
			t.Errorf("the report on %d workers differs from Run's", workers)
		}
		return table
	}
	table := replay(1)
	// Given is a sum of fractions, so it also shows the order of adding.
	if !reflect.DeepEqual(replay(4).Cells(), table.Cells()) {
		t.Error("the table on 4 workers differs from the table on 1")
	}

	type key struct{ player, hand int }
	type sums struct{ cards, plain, chose, won int }
	gotSums, want := map[key]sums{}, map[key]sums{}
	for _, c := range table.Cells() {
		if c.Count < 1 || c.Given < 0 || c.Given > float64(c.Count) {
			t.Fatalf("impossible cell %+v", c)
		}
		s := gotSums[key{c.Player, c.Hand}]
		s.cards += c.Count
		s.won += c.Won
		if c.Suit == simulator.SuitPlain {
			s.plain += c.Count
		}
		if c.Chose {
			s.chose += c.Count
		}
		gotSums[key{c.Player, c.Hand}] = s
	}
	for _, c := range bids.Cells() {
		if bids.Players[c.Player].Kind != simulator.KindReckoner {
			continue
		}
		s := want[key{c.Player, c.Hand}]
		s.cards += c.Hand * c.Count
		s.won += c.Tricks * c.Count
		if !c.Trump {
			s.plain += c.Hand * c.Count
		}
		if c.Chose {
			s.chose += c.Hand * c.Count
		}
		want[key{c.Player, c.Hand}] = s
	}
	if !reflect.DeepEqual(gotSums, want) {
		t.Errorf("cards, cards without trumps, cards of the chooser and tricks won\n%+v\nwant\n%+v", gotSums, want)
	}
}

// Worked by hand from worthCells.
func TestWorthTablePrints(t *testing.T) {
	t.Parallel()
	table, err := simulator.NewWorthTable(makeHeader(t, 1, 12, "a=reckoner", "b=reckoner", "random", "random"), worthCells())
	if err != nil {
		t.Fatal(err)
	}
	const head = "n given won diff"
	tests := []struct {
		name  string
		print simulator.WorthPrint
		want  []string
	}{
		{"chose then length", simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByWorthChose, simulator.ByLength}, Player: "a=reckoner"}, []string{
			"player chose length " + head,
			"a=reckoner yes 1-2 2 0.750 0.500 -0.250",
			"a=reckoner no 1-2 2 0.550 0.500 -0.050",
			"a=reckoner no 3-4 2 0.250 0.000 -0.250",
			"a=reckoner no 5+ 4 0.500 0.750 +0.250",
		}},
		{"hands 3 to 12 pooled", simulator.WorthPrint{MinHand: 3, MaxHand: 12}, []string{
			"player " + head,
			"a=reckoner 6 0.517 0.333 -0.183",
			"b=reckoner 1 0.750 1.000 +0.250",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := table.Print(&out, tt.print); err != nil {
				t.Fatal(err)
			}
			if rows := tableRows(out.String()); !slices.Equal(rows, tt.want) {
				t.Errorf("rows\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}
