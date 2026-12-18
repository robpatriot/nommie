package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

var bidsRunArgs = []string{"-games", "4", "-seed", "1", "a=reckoner:SampleDeals=0", "random", "random", "random"}

// expectedBids is what the bids command should print for the record at
// path, played again under the build that wrote it, without the line that
// marks a modified build.
func expectedBids(t *testing.T, path string, o simulator.BidPrint) string {
	t.Helper()
	h := headerOf(t, path)
	_, bids, _, err := simulator.Run(context.Background(), h, io.Discard, 1)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	want.WriteString("4 games; seed 1\n")
	if err := bids.Print(&want, o); err != nil {
		t.Fatal(err)
	}
	return want.String()
}

func TestBidsPrintsTheTableAsAsked(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", bidsRunArgs...)
	tests := map[string]struct {
		flags []string
		print simulator.BidPrint
	}{
		"no flags":    {nil, simulator.BidPrint{}},
		"cut by two":  {[]string{"-by", "hand,chose"}, simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByHand, simulator.ByChose}}},
		"one player":  {[]string{"-player", "a=reckoner:SampleDeals=0"}, simulator.BidPrint{Player: "a=reckoner:SampleDeals=0"}},
		"each bid":    {[]string{"-each-bid", "-by", "trump"}, simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByTrump}, EachBid: true}},
		"one worker":  {[]string{"-workers", "1", "-by", "position"}, simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByPosition}}},
		"all at once": {[]string{"-by", "position,trump", "-player", "random", "-each-bid", "-workers", "3"}, simulator.BidPrint{Cuts: []simulator.BidCut{simulator.ByPosition, simulator.ByTrump}, Player: "random", EachBid: true}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, testBuild, append(append([]string{"bids"}, tt.flags...), path)...)
			if r.err != nil {
				t.Fatal(r.err)
			}
			if want := expectedBids(t, path, tt.print); r.stdout.String() != want {
				t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want)
			}
			if r.stderr.Len() != 0 {
				t.Errorf("standard error is not empty:\n%s", r.stderr.String())
			}
		})
	}
}

// The first line marks a build that matches no commit when either the
// record's build or the program's is modified.
func TestBidsMarksAModifiedBuild(t *testing.T) {
	t.Parallel()
	const warning = "Built from code that matches no commit: this run cannot be tied to a version.\n"
	modified := testBuild
	modified.Modified = true
	cleanRecord := writeRecord(t, testBuild, "clean.jsonl", bidsRunArgs...)
	modifiedRecord := writeRecord(t, modified, "modified.jsonl", bidsRunArgs...)
	tests := []struct {
		name    string
		program simulator.Build
		record  string
		marked  bool
	}{
		{"neither", testBuild, cleanRecord, false},
		{"the program", modified, cleanRecord, true},
		{"the record", testBuild, modifiedRecord, true},
		{"both", modified, modifiedRecord, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, tt.program, "bids", tt.record)
			if r.err != nil {
				t.Fatal(r.err)
			}
			want := expectedBids(t, tt.record, simulator.BidPrint{})
			if tt.marked {
				want = warning + want
			}
			if r.stdout.String() != want {
				t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want)
			}
		})
	}
}

// Every refusal exits with its reason, prefixed by the record's path when
// the fault is in the record or its replay, and writes nothing to standard
// output.
func TestBidsRefusals(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := writeRecord(t, testBuild, "good.jsonl", bidsRunArgs...)
	record, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	l := lines(string(record))
	cut := write("cut.jsonl", strings.Join(l[:len(l)-1], "\n")+"\n")
	altered := write("altered.jsonl", strings.Replace(string(record), `"scores":[`, `"scores":[1000`, 1))
	garbage := write("garbage.jsonl", "not a record\n")
	other := testBuild
	other.Commit = "fedcba9876543210"

	tests := []struct {
		name   string
		build  simulator.Build
		args   []string
		inErr  string
		prefix string
	}{
		{"no record", testBuild, nil, "name one record", ""},
		{"two records", testBuild, []string{good, good}, "name one record", ""},
		{"unknown cut", testBuild, []string{"-by", "hand,suit", good}, `"suit"`, ""},
		{"cut twice", testBuild, []string{"-by", "hand,hand", good}, `"hand"`, ""},
		{"unknown player", testBuild, []string{"-player", "b=reckoner:SampleDeals=0", good}, "a=reckoner:SampleDeals=0", ""},
		{"zero workers", testBuild, []string{"-workers", "0", good}, "-workers", ""},
		{"missing file", testBuild, []string{filepath.Join(dir, "absent.jsonl")}, "absent.jsonl", ""},
		{"not a record", testBuild, []string{garbage}, "header", garbage + ": "},
		{"cut short", testBuild, []string{cut}, "cut short", cut + ": "},
		{"altered score", testBuild, []string{altered}, "did not replay as recorded", altered + ": "},
		{"another commit", other, []string{good}, "commit", good + ": "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, tt.build, append([]string{"bids"}, tt.args...)...)
			if r.err == nil {
				t.Fatal("bids returned no error")
			}
			if !strings.Contains(r.err.Error(), tt.inErr) {
				t.Errorf("error %q does not contain %q", r.err, tt.inErr)
			}
			if !strings.HasPrefix(r.err.Error(), tt.prefix) {
				t.Errorf("error %q does not begin with %q", r.err, tt.prefix)
			}
			if r.stdout.Len() != 0 {
				t.Errorf("standard output is not empty:\n%s", r.stdout.String())
			}
		})
	}
}

func TestBidsUsage(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "bids")
	for _, want := range []string{"usage: simulator bids", "-by", "-player", "-each-bid", "-workers"} {
		if !strings.Contains(r.stderr.String(), want) {
			t.Errorf("usage does not name %q:\n%s", want, r.stderr.String())
		}
	}
}
