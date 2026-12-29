package simulator_test

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

var testBuild = simulator.Build{Commit: "0123456789abcdef", Modified: false, Go: "go-test", Arch: "arch-test"}

func play(t testing.TB, h simulator.Header, n int) simulator.Game {
	t.Helper()
	g, err := simulator.Play(h, n)
	if err != nil {
		t.Fatalf("Play(%d): %v", n, err)
	}
	return g
}

func TestNewHeaderRoundsUpToACycle(t *testing.T) {
	t.Parallel()
	specs := []string{"random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6", "reckoner:SampleDeals=0,RuffVoid=0.5", "reckoner:SampleDeals=0,SideLength=0.3"}
	rapid.Check(t, func(t *rapid.T) {
		var players [engine.Seats]simulator.Player
		for i := range players {
			p, err := simulator.ParsePlayer(rapid.SampledFrom(specs).Draw(t, "player"))
			if err != nil {
				t.Fatal(err)
			}
			players[i] = p
		}
		games := rapid.IntRange(1, 500).Draw(t, "games")
		h, err := simulator.NewHeader(testBuild, players, 1, games)
		if err != nil {
			t.Fatal(err)
		}
		cycle := h.Cycle()
		if h.Games < games || h.Games >= games+cycle || h.Games%cycle != 0 {
			t.Fatalf("%d games with cycle %d became %d", games, cycle, h.Games)
		}
	})
}

// runAll plays a header and returns what Run gives, with the record.
func runAll(t testing.TB, h simulator.Header, workers int) (simulator.Report, simulator.BidTable, []byte) {
	t.Helper()
	var buf bytes.Buffer
	report, bids, _, err := simulator.Run(context.Background(), h, &buf, workers)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return report, bids, buf.Bytes()
}

// Another seed is how a result is confirmed, and another number is another
// game: were either ignored, one game would be counted many times over.
func TestSeedAndNumberChangeTheGame(t *testing.T) {
	t.Parallel()
	// Four copies of one player are always seated alike.
	specs := []string{"random", "random", "random", "random"}
	one, two := makeHeader(t, 1, 4, specs...), makeHeader(t, 2, 4, specs...)
	seen := map[[engine.Seats]int]bool{}
	for n := range one.Games {
		seen[play(t, one, n).Scores] = true
		seen[play(t, two, n).Scores] = true
	}
	if len(seen) != 8 {
		t.Errorf("8 different games gave %d different score lines", len(seen))
	}
}

func TestParsePlayer(t *testing.T) {
	t.Parallel()
	const spec = "a=reckoner:SideLength=0.6,RuffVoid=0.5"
	p := mustPlayer(t, spec)
	want := reckoner.DefaultSettings()
	want.SideLength = 0.6
	want.RuffVoid = 0.5
	if p.Name != spec || p.Label != "a" || p.Kind != simulator.KindReckoner || p.Settings == nil || *p.Settings != want {
		t.Errorf("got %+v, want label a and settings %+v", p, want)
	}
}

// A setting that was ignored would measure another player than the one named.
func TestParsePlayerRefusesASettingItWouldIgnore(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{"reckoner:SideLenth=0.6", "reckoner:sidelength=0.6", "reckoner:SideLength=null", "reckoner:SideLength=0.6,SideLength=0.3"} {
		if p, err := simulator.ParsePlayer(spec); err == nil {
			t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
		}
	}
}

// The times differ from run to run, but not whose decisions they are.
func TestWorkersDoNotChangeTheResult(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 17, 12, "random", "random", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.6")
	run := func(workers int) (simulator.Report, simulator.BidTable, []int, []byte) {
		var record bytes.Buffer
		report, bids, timing, err := simulator.Run(context.Background(), h, &record, workers)
		if err != nil {
			t.Fatal(err)
		}
		var decisions []int
		for _, p := range timing.Players {
			decisions = append(decisions, p.Decisions)
		}
		return report, bids, decisions, record.Bytes()
	}
	wantReport, wantBids, wantDecisions, wantRecord := run(1)
	// A seat decides its bid, each card and, when it is the chooser, trump.
	fromBids := make([]int, len(wantBids.Players))
	for _, c := range wantBids.Cells() {
		fromBids[c.Player] += c.Count * (1 + c.Hand)
		if c.Chose {
			fromBids[c.Player] += c.Count
		}
	}
	if !reflect.DeepEqual(wantDecisions, fromBids) {
		t.Errorf("decisions %v, the bid table gives %v", wantDecisions, fromBids)
	}
	for _, workers := range []int{3, h.Games + 7} {
		report, bids, decisions, record := run(workers)
		if !bytes.Equal(record, wantRecord) {
			t.Errorf("the record on %d workers differs from the record on 1", workers)
		}
		if !reflect.DeepEqual(report, wantReport) {
			t.Errorf("the report on %d workers differs from the report on 1", workers)
		}
		if !reflect.DeepEqual(bids.Cells(), wantBids.Cells()) {
			t.Errorf("the bid table on %d workers differs from the table on 1", workers)
		}
		if !reflect.DeepEqual(decisions, wantDecisions) {
			t.Errorf("decisions %v on %d workers, %v on 1", decisions, workers, wantDecisions)
		}
	}
}
