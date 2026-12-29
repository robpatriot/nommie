package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

var worthRunArgs = []string{"-games", "4", "-seed", "1", "a=reckoner:SampleDeals=0", "random", "random", "random"}

func TestWorthPrintsTheTableAsAsked(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", worthRunArgs...)
	r := runArgs(t, testBuild, "worth", "-by", "suit,rank", "-player", "a=reckoner:SampleDeals=0", "-hands", "3-5", path)
	if r.err != nil {
		t.Fatal(r.err)
	}
	record, closeRecord, err := openRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRecord()
	_, table, err := simulator.ReplayWorth(context.Background(), testBuild, record, 1)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	want.WriteString("4 games; seed 1\n")
	if err := table.Print(&want, simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.BySuit, simulator.ByRank}, Player: "a=reckoner:SampleDeals=0", MinHand: 3, MaxHand: 5}); err != nil {
		t.Fatal(err)
	}
	if r.stdout.String() != want.String() {
		t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want.String())
	}
}

func TestWorthRefusesAPlayerThatGivesNoChances(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", worthRunArgs...)
	r := runArgs(t, testBuild, "worth", "-player", "random", path)
	if r.err == nil || r.stdout.Len() != 0 {
		t.Errorf("error %v, standard output:\n%s", r.err, r.stdout.String())
	}
}

// Every command that replays a record marks a build that matches no commit,
// the record's or the program's, and a run with a faulty move.
func TestWriteReplayedMarksModifiedAndFaultyRuns(t *testing.T) {
	t.Parallel()
	modified := testBuild
	modified.Modified = true
	table := func(w io.Writer) error {
		_, err := io.WriteString(w, "the table\n")
		return err
	}
	for name, builds := range map[string][2]simulator.Build{"the record": {modified, testBuild}, "the program": {testBuild, modified}} {
		h, err := simulator.NewHeader(builds[0], playersFor(t, "random", "random", "random", "random"), 7, 4)
		if err != nil {
			t.Fatal(err)
		}
		report, err := simulator.NewReport(h)
		if err != nil {
			t.Fatal(err)
		}
		if err := report.Add(simulator.Game{Scores: [4]int{1, 2, 3, 4}, Winners: []int{3}, Faults: &[4]int{0, 1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := writeReplayed(&out, h, builds[1], report, table); err != nil {
			t.Fatal(err)
		}
		l := lines(out.String())
		if len(l) != 4 || !strings.Contains(l[0], "matches no commit") || l[3] != simulator.FaultyRun {
			t.Errorf("%s modified, with a faulty move:\n%s", name, out.String())
		}
	}
}
