package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

var worthRunArgs = []string{"-games", "4", "-seed", "1", "a=reckoner:SampleDeals=0", "random", "random", "random"}

// expectedWorth is what the worth command should print for the record at
// path, played again under the build that wrote it, without the line that
// marks a modified build.
func expectedWorth(t *testing.T, path string, o simulator.WorthPrint) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	record, err := simulator.OpenRecord(bufio.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	report, table, err := simulator.ReplayWorth(context.Background(), record.Header().Build, record, 1)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	want.WriteString("4 games; seed 1\n")
	if report.Games != 4 {
		t.Fatalf("the replay counts %d games, want 4", report.Games)
	}
	if err := table.Print(&want, o); err != nil {
		t.Fatal(err)
	}
	return want.String()
}

func TestWorthPrintsTheTableAsAsked(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", worthRunArgs...)
	tests := map[string]struct {
		flags []string
		print simulator.WorthPrint
	}{
		"no flags":   {nil, simulator.WorthPrint{}},
		"cut by two": {[]string{"-by", "suit,rank"}, simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.BySuit, simulator.ByRank}}},
		"one player": {[]string{"-player", "a=reckoner:SampleDeals=0"}, simulator.WorthPrint{Player: "a=reckoner:SampleDeals=0"}},
		"hands pooled": {[]string{"-hands", "10-13", "-by", "chose"},
			simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByWorthChose}, MinHand: 10, MaxHand: 13}},
		"one hand size": {[]string{"-hands", "2-2", "-by", "hand,length"},
			simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByWorthHand, simulator.ByLength}, MinHand: 2, MaxHand: 2}},
		"one worker": {[]string{"-workers", "1", "-by", "length"}, simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByLength}}},
		"all at once": {[]string{"-by", "hand,chose,suit,rank,length", "-player", "a=reckoner:SampleDeals=0", "-hands", "3-5", "-workers", "3"},
			simulator.WorthPrint{Cuts: []simulator.WorthCut{simulator.ByWorthHand, simulator.ByWorthChose, simulator.BySuit, simulator.ByRank, simulator.ByLength},
				Player: "a=reckoner:SampleDeals=0", MinHand: 3, MaxHand: 5}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, testBuild, append(append([]string{"worth"}, tt.flags...), path)...)
			if r.err != nil {
				t.Fatal(r.err)
			}
			if want := expectedWorth(t, path, tt.print); r.stdout.String() != want {
				t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want)
			}
			if r.stderr.Len() != 0 {
				t.Errorf("standard error is not empty:\n%s", r.stderr.String())
			}
		})
	}
}

// With -hands and a cut other than hand, each row pools the hand sizes:
// there is one row for each value of the cut.
func TestWorthPoolsTheHandSizes(t *testing.T) {
	t.Parallel()
	path := writeRecord(t, testBuild, "run.jsonl", worthRunArgs...)
	r := runArgs(t, testBuild, "worth", "-hands", "10-13", "-by", "chose", path)
	if r.err != nil {
		t.Fatal(r.err)
	}
	l := lines(r.stdout.String())
	// The games line, the line of meanings, the heads, then a row for the
	// seat that chose and one for those that did not.
	if len(l) != 5 {
		t.Fatalf("%d lines, want 5:\n%s", len(l), r.stdout.String())
	}
	for i, want := range []string{"yes", "no"} {
		if fields := strings.Fields(l[3+i]); len(fields) < 2 || fields[1] != want {
			t.Errorf("row %d is %q, want chose %q", i, l[3+i], want)
		}
	}
}

// The first line marks a build that matches no commit when either the
// record's build or the program's is modified.
func TestWorthMarksAModifiedBuild(t *testing.T) {
	t.Parallel()
	const warning = "Built from code that matches no commit: this run cannot be tied to a version.\n"
	modified := testBuild
	modified.Modified = true
	cleanRecord := writeRecord(t, testBuild, "clean.jsonl", worthRunArgs...)
	modifiedRecord := writeRecord(t, modified, "modified.jsonl", worthRunArgs...)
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
			r := runArgs(t, tt.program, "worth", tt.record)
			if r.err != nil {
				t.Fatal(r.err)
			}
			want := expectedWorth(t, tt.record, simulator.WorthPrint{})
			if tt.marked {
				want = warning + want
			}
			if r.stdout.String() != want {
				t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want)
			}
		})
	}
}

// Every refusal exits with its reason and writes nothing to standard
// output. The refusals the header shows are made before any game is played
// again: a record whose games would not replay is refused for its player
// all the same, not for its games.
func TestWorthRefusals(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := writeRecord(t, testBuild, "good.jsonl", worthRunArgs...)
	allRandom := writeRecord(t, testBuild, "random.jsonl", "-games", "4", "-seed", "1", "random", "random", "random", "random")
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
		{"unknown cut", testBuild, []string{"-by", "suit,position", good}, `"position"`, "-by:"},
		{"cut twice", testBuild, []string{"-by", "rank,rank", good}, `"rank"`, "-by:"},
		{"empty cut", testBuild, []string{"-by", "suit,", good}, "empty", "-by:"},
		{"zero workers", testBuild, []string{"-workers", "0", good}, "-workers", ""},
		{"unknown player", testBuild, []string{"-player", "b=reckoner:SampleDeals=0", good}, "a=reckoner:SampleDeals=0", "-player:"},
		{"unknown player, games altered", testBuild, []string{"-player", "b=reckoner:SampleDeals=0", altered}, "a=reckoner:SampleDeals=0", "-player:"},
		{"random player", testBuild, []string{"-player", "random", good}, "random", "-player:"},
		{"random player, games altered", testBuild, []string{"-player", "random", altered}, "random", "-player:"},
		{"no Reckoner", testBuild, []string{allRandom}, "Reckoner", ""},
		{"hands without hyphen", testBuild, []string{"-hands", "10", good}, "10", "-hands:"},
		{"hands not numbers", testBuild, []string{"-hands", "a-b", good}, "a-b", "-hands:"},
		{"hands below 2", testBuild, []string{"-hands", "1-5", good}, "1-5", "-hands:"},
		{"hands above 13", testBuild, []string{"-hands", "10-14", good}, "10-14", "-hands:"},
		{"hands reversed", testBuild, []string{"-hands", "9-3", good}, "9-3", "-hands:"},
		{"hands with a sign", testBuild, []string{"-hands", "-3-5", good}, "-3-5", "-hands:"},
		{"hands with a plus", testBuild, []string{"-hands", "+3-5", good}, "+3-5", "-hands:"},
		{"hands given empty", testBuild, []string{"-hands", "", good}, `""`, "-hands:"},
		{"missing file", testBuild, []string{filepath.Join(dir, "absent.jsonl")}, "absent.jsonl", ""},
		{"not a record", testBuild, []string{garbage}, "header", garbage + ": "},
		{"cut short", testBuild, []string{cut}, "cut short", cut + ": "},
		{"altered score", testBuild, []string{altered}, "did not replay as recorded", altered + ": "},
		{"another commit", other, []string{good}, "commit", good + ": "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, tt.build, append([]string{"worth"}, tt.args...)...)
			if r.err == nil {
				t.Fatal("worth returned no error")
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

func TestWorthUsage(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "worth", "-h")
	if !errors.Is(r.err, flag.ErrHelp) {
		t.Fatalf("worth -h returned %v", r.err)
	}
	for _, want := range []string{"usage: " + worthUsage, "-by", "-player", "-hands", "-workers"} {
		if !strings.Contains(r.stderr.String(), want) {
			t.Errorf("usage does not name %q:\n%s", want, r.stderr.String())
		}
	}
}

func TestMainUsageListsWorth(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-h")
	if !errors.Is(r.err, flag.ErrHelp) {
		t.Fatalf("-h returned %v", r.err)
	}
	if !strings.Contains(r.stderr.String(), worthUsage) {
		t.Errorf("usage does not list %q:\n%s", worthUsage, r.stderr.String())
	}
}

// A run in which a player made a faulty move is marked on the last line,
// after the table, for every command that replays a record.
func TestWriteReplayedMarksAFaultyRunLast(t *testing.T) {
	t.Parallel()
	var players [4]simulator.Player
	for i, spec := range []string{"a=reckoner:SampleDeals=0", "random", "random", "random"} {
		p, err := simulator.ParsePlayer(spec)
		if err != nil {
			t.Fatal(err)
		}
		players[i] = p
	}
	h, err := simulator.NewHeader(testBuild, players, 7, 4)
	if err != nil {
		t.Fatal(err)
	}
	report, err := simulator.NewReport(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.Add(simulator.Game{Number: 0, Scores: [4]int{1, 2, 3, 4}, Winners: []int{3}, Faults: &[4]int{0, 1, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	table := func(w io.Writer) error {
		_, err := io.WriteString(w, "the table\n")
		return err
	}
	if err := writeReplayed(&out, h, testBuild, report, table); err != nil {
		t.Fatal(err)
	}
	want := "1 games; seed 7\nthe table\n" + simulator.FaultyRun + "\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
}
