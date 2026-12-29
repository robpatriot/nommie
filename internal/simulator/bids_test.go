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

const bidColumns = "n made high 1 high 2 high 3+ low 1 low 2 low 3+ mean bid mean tricks lost"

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

// A replay gives the report and the table of bids that Run gave.
func TestReplayGivesWhatRunGave(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 7, 12, "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "random", "random")
	report, table, data := runAll(t, h, 2)
	rr, err := simulator.OpenRecord(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	gotReport, gotTable, err := simulator.Replay(context.Background(), h.Build, rr, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotReport, report) {
		t.Errorf("report %+v, want %+v", gotReport, report)
	}
	if !reflect.DeepEqual(gotTable.Cells(), table.Cells()) {
		t.Error("the table differs from Run's")
	}
}

func TestReplaysRefuseWhatWouldNotReplay(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 8, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	_, _, data := runAll(t, h, 2)
	altered := bytes.Replace(data, []byte(`"scores":[`), []byte(`"scores":[1`), 1)
	other := h.Build
	other.Commit = "bbbb2222"

	replays := map[string]func(simulator.Build, *simulator.RecordReader) error{
		"Replay": func(build simulator.Build, r *simulator.RecordReader) error {
			_, _, err := simulator.Replay(context.Background(), build, r, 1)
			return err
		},
		"ReplayWorth": func(build simulator.Build, r *simulator.RecordReader) error {
			_, _, err := simulator.ReplayWorth(context.Background(), build, r, 1)
			return err
		},
	}
	for name, replay := range replays {
		for _, tt := range []struct {
			name  string
			build simulator.Build
			data  []byte
		}{{"an altered game", h.Build, altered}, {"another commit", other, data}} {
			t.Run(name+" of "+tt.name, func(t *testing.T) {
				t.Parallel()
				rr, err := simulator.OpenRecord(bytes.NewReader(tt.data))
				if err != nil {
					t.Fatal(err)
				}
				if err := replay(tt.build, rr); err == nil {
					t.Error("no error")
				}
			})
		}
	}
}

// tableRows returns the rows of a printed table, less its first line, with
// the white space between cells made one space.
func tableRows(out string) []string {
	var rows []string
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n")[1:] {
		rows = append(rows, strings.Join(strings.Fields(line), " "))
	}
	return rows
}

// Worked by hand: the first case holds a bid missed by every distance, the
// others the cells of bidGroups.
func TestBidTablePrints(t *testing.T) {
	t.Parallel()
	var spread []simulator.BidCell
	for tricks, count := range map[int]int{3: 50, 2: 20, 1: 10, 0: 5, 4: 10, 5: 4, 7: 1} {
		spread = append(spread, simulator.BidCell{Player: 0, Hand: 7, Position: 2, Trump: true, Bid: 3, Tricks: tricks, Count: count})
	}
	tests := []struct {
		name  string
		cells []simulator.BidCell
		print simulator.BidPrint
		want  []string
	}{
		{"every distance", spread, simulator.BidPrint{}, []string{
			"player " + bidColumns,
			"reckoner 100 50.0% 20.0% 10.0% 5.0% 10.0% 4.0% 1.0% 3.00 2.67 5.33",
		}},
		{"chose then hand", bidGroups(), simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByChose, simulator.ByHand}, Player: "reckoner"}, []string{
			"player chose hand " + bidColumns,
			"reckoner yes 2 1 0.0% 0.0% 0.0% 0.0% 100.0% 0.0% 0.0% 1.00 2.00 9.00",
			"reckoner yes 3 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner no 2 3 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"reckoner no 3 2 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
		}},
		{"hand and each bid", bidGroups(), simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByHand}, EachBid: true, Player: "reckoner"}, []string{
			"player hand bid " + bidColumns,
			"reckoner 2 1 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"reckoner 2 all 4 75.0% 0.0% 0.0% 0.0% 25.0% 0.0% 0.0% 1.00 1.25 2.25",
			"reckoner 3 1 2 100.0% 0.0% 0.0% 0.0% 0.0% 0.0% 0.0% 1.00 1.00 0.00",
			"reckoner 3 2 1 0.0% 0.0% 100.0% 0.0% 0.0% 0.0% 0.0% 2.00 0.00 12.00",
			"reckoner 3 all 3 66.7% 0.0% 33.3% 0.0% 0.0% 0.0% 0.0% 1.33 0.67 4.00",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := bidWorked(t, tt.cells).Print(&out, tt.print); err != nil {
				t.Fatal(err)
			}
			if rows := tableRows(out.String()); !slices.Equal(rows, tt.want) {
				t.Errorf("rows\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}
