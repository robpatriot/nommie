package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

var testBuild = simulator.Build{Commit: "0123456789abcdef", Modified: false, Go: "go-test", Arch: "arch-test"}

// result is what one call of run wrote.
type result struct {
	stdout, stderr bytes.Buffer
	err            error
}

func runArgs(t *testing.T, build simulator.Build, args ...string) *result {
	t.Helper()
	var r result
	r.err = run(context.Background(), args, &r.stdout, &r.stderr, build)
	return &r
}

func lines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// runRecorded runs with the record written to a file of the test's own,
// whose path it returns beside the result.
func runRecorded(t *testing.T, build simulator.Build, args ...string) (*result, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.jsonl")
	return runArgs(t, build, append([]string{"-o", path}, args...)...), path
}

// recordLines returns the lines of the record at path.
func recordLines(t *testing.T, path string) []string {
	t.Helper()
	record, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return lines(string(record))
}

// headerOf decodes the header of the record at path.
func headerOf(t *testing.T, path string) simulator.Header {
	t.Helper()
	l := recordLines(t, path)
	if len(l) == 0 {
		t.Fatal("the record is empty")
	}
	var h simulator.Header
	if err := json.Unmarshal([]byte(l[0]), &h); err != nil {
		t.Fatalf("decoding the first line %q: %v", l[0], err)
	}
	return h
}

func TestRecordGoesToTheFileAndReportToStdout(t *testing.T) {
	t.Parallel()
	r, path := runRecorded(t, testBuild, "-games", "4", "-seed", "5", "reckoner:SampleDeals=0", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	h := headerOf(t, path)
	if h.Build != testBuild {
		t.Errorf("header build = %+v, want %+v", h.Build, testBuild)
	}
	if h.Format != simulator.Format || h.Games != 4 {
		t.Errorf("header = %+v", h)
	}
	out := recordLines(t, path)
	if len(out) != h.Games+1 {
		t.Fatalf("the record has %d lines, want %d", len(out), h.Games+1)
	}
	for n, line := range out[1:] {
		var g simulator.Game
		if err := json.Unmarshal([]byte(line), &g); err != nil {
			t.Fatalf("game line %d: %v", n, err)
		}
		if g.Number != n {
			t.Errorf("line %d holds game %d", n, g.Number)
		}
	}

	stdout := lines(r.stdout.String())
	if len(stdout) == 0 {
		t.Fatal("nothing on standard output")
	}
	for _, name := range []string{"reckoner:SampleDeals=0", "random"} {
		if !strings.Contains(r.stdout.String(), name) {
			t.Errorf("the report does not name %q:\n%s", name, r.stdout.String())
		}
	}
	if last := stdout[len(stdout)-1]; !strings.Contains(last, "5") {
		t.Errorf("last line %q does not give the seed", last)
	}
	if strings.Contains(r.stdout.String(), `"format"`) {
		t.Errorf("the record reached standard output:\n%s", r.stdout.String())
	}
	if r.stderr.Len() != 0 {
		t.Errorf("standard error is not empty:\n%s", r.stderr.String())
	}
}

// The record written to a file holds the bytes Run writes for the header.
func TestRecordFileHoldsWhatRunWrites(t *testing.T) {
	t.Parallel()
	r, path := runRecorded(t, testBuild, "-games", "4", "-seed", "5", "reckoner:SampleDeals=0", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	var want bytes.Buffer
	if _, _, _, err := simulator.Run(context.Background(), headerOf(t, path), &want, 1); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want.Bytes()) {
		t.Errorf("record file:\n%s\nwant:\n%s", got, want.Bytes())
	}
}

func TestNoRecordWithoutAFile(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-games", "1", "-seed", "1", "random", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if strings.Contains(r.stdout.String(), `"format"`) || strings.Contains(r.stdout.String(), `"scores"`) {
		t.Errorf("a record reached standard output:\n%s", r.stdout.String())
	}
}

// Standard output holds the report, the bid table with no cut, the
// decision times and the closing line, each table after a blank line; the
// neighbours come between the report and the bid table only when asked
// for.
func TestRunOutputInOrder(t *testing.T) {
	t.Parallel()
	players := []string{"p1=reckoner:SampleDeals=0", "p2=random", "p2=random", "p2=random"}
	for _, neighbours := range []bool{false, true} {
		args := []string{"-games", "4", "-seed", "5"}
		if neighbours {
			args = append(args, "-neighbours")
		}
		modified := testBuild
		modified.Modified = true
		r, path := runRecorded(t, modified, append(args, players...)...)
		if r.err != nil {
			t.Fatal(r.err)
		}
		report, bids, _, err := simulator.Run(context.Background(), headerOf(t, path), io.Discard, 1)
		if err != nil {
			t.Fatal(err)
		}
		var want bytes.Buffer
		want.WriteString("Built from code that matches no commit: this run cannot be tied to a version.\n")
		if err := report.Print(&want); err != nil {
			t.Fatal(err)
		}
		want.WriteString("\n")
		if neighbours {
			if err := report.PrintNeighbours(&want); err != nil {
				t.Fatal(err)
			}
			want.WriteString("\n")
		}
		if err := bids.Print(&want, simulator.BidPrint{}); err != nil {
			t.Fatal(err)
		}
		want.WriteString("\n")
		got := r.stdout.String()
		if !strings.HasPrefix(got, want.String()) {
			t.Fatalf("-neighbours %v: standard output:\n%s\ndoes not begin with:\n%s", neighbours, got, want.String())
		}
		rest := lines(strings.TrimPrefix(got, want.String()))
		// The decision times: a heading, a row for each of two players and
		// the closing line.
		if len(rest) != 4 || !strings.Contains(rest[0], "decisions") || !strings.HasPrefix(rest[3], "seed 5;") {
			t.Errorf("-neighbours %v: after the bid table:\n%s", neighbours, strings.Join(rest, "\n"))
		}
		if r.stderr.Len() != 0 {
			t.Errorf("standard error is not empty:\n%s", r.stderr.String())
		}
	}
}

// A run of one different player has no neighbours, and -neighbours prints
// none.
func TestNeighboursOfOnePlayerPrintNothing(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-neighbours", "-games", "2", "-seed", "1", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if strings.Contains(r.stdout.String(), "beside") {
		t.Errorf("neighbours printed for one player:\n%s", r.stdout.String())
	}
	if strings.Contains(r.stdout.String(), "\n\n\n") {
		t.Errorf("two blank lines in a row:\n%s", r.stdout.String())
	}
}

func TestExplicitSeedIsHonoured(t *testing.T) {
	t.Parallel()
	for _, seed := range []uint64{0, 7} {
		args := []string{"-games", "1", "-seed", strconv.FormatUint(seed, 10), "random", "random", "random", "random"}
		a, aPath := runRecorded(t, testBuild, args...)
		b, bPath := runRecorded(t, testBuild, args...)
		if a.err != nil || b.err != nil {
			t.Fatalf("errors: %v, %v", a.err, b.err)
		}
		if got := headerOf(t, aPath).Seed; got != seed {
			t.Errorf("-seed %d gave header seed %d", seed, got)
		}
		if !slices.Equal(recordLines(t, aPath), recordLines(t, bPath)) {
			t.Errorf("-seed %d: two runs wrote different records", seed)
		}
	}
}

func TestDrawnSeed(t *testing.T) {
	t.Parallel()
	args := []string{"-games", "1", "random", "random", "random", "random"}
	var seeds [2]uint64
	for i := range seeds {
		r, path := runRecorded(t, testBuild, args...)
		if r.err != nil {
			t.Fatal(r.err)
		}
		seeds[i] = headerOf(t, path).Seed
		if seeds[i] >= 1<<53 {
			t.Errorf("drawn seed %d is not below 2^53", seeds[i])
		}
		l := lines(r.stdout.String())
		if last := l[len(l)-1]; !strings.Contains(last, strconv.FormatUint(seeds[i], 10)) {
			t.Errorf("last line %q does not give the seed %d", last, seeds[i])
		}
	}
	if seeds[0] == seeds[1] {
		t.Errorf("two runs drew the same seed %d", seeds[0])
	}
}

// A run refused for its arguments creates no file, leaves a file that
// exists as it was, and writes nothing to standard output.
func TestBadArgumentsWriteNoRecord(t *testing.T) {
	t.Parallel()
	tests := map[string][]string{
		"no players":        {},
		"three players":     {"random", "random", "random"},
		"five players":      {"random", "random", "random", "random", "random"},
		"unknown player":    {"random", "random", "random", "other"},
		"bad settings":      {"random", "random", "random", "reckoner:SampleDeals=0,Nonexistent=1"},
		"zero games":        {"-games", "0", "random", "random", "random", "random"},
		"negative games":    {"-games", "-1", "random", "random", "random", "random"},
		"unknown flag":      {"-bogus", "random", "random", "random", "random"},
		"games not a num":   {"-games", "x", "random", "random", "random", "random"},
		"zero workers":      {"-workers", "0", "random", "random", "random", "random"},
		"negative workers":  {"-workers", "-1", "random", "random", "random", "random"},
		"workers not a num": {"-workers", "x", "random", "random", "random", "random"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			absent := filepath.Join(dir, "absent.jsonl")
			r := runArgs(t, testBuild, append([]string{"-o", absent}, args...)...)
			if r.err == nil {
				t.Error("run returned no error")
			}
			if r.stdout.Len() != 0 {
				t.Errorf("standard output is not empty:\n%s", r.stdout.String())
			}
			if _, err := os.Stat(absent); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the record file was created: %v", err)
			}

			existing := filepath.Join(dir, "existing.jsonl")
			const kept = "kept\n"
			if err := os.WriteFile(existing, []byte(kept), 0o600); err != nil {
				t.Fatal(err)
			}
			if r := runArgs(t, testBuild, append([]string{"-o", existing}, args...)...); r.err == nil {
				t.Error("run returned no error")
			}
			if got, err := os.ReadFile(existing); err != nil || string(got) != kept {
				t.Errorf("the existing file holds %q (%v), want it unchanged", got, err)
			}
		})
	}
}

func TestRecordFileThatCannotBeCreatedEndsTheRun(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing", "run.jsonl")
	r := runArgs(t, testBuild, "-o", path, "-games", "1", "-seed", "1", "random", "random", "random", "random")
	if r.err == nil {
		t.Fatal("run returned no error")
	}
	if r.stdout.Len() != 0 {
		t.Errorf("standard output is not empty:\n%s", r.stdout.String())
	}
}

func TestExistingRecordFileIsReplaced(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "run.jsonl")
	if err := os.WriteFile(path, []byte(strings.Repeat("old line\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := runArgs(t, testBuild, "-o", path, "-games", "1", "-seed", "1", "random", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if l := recordLines(t, path); len(l) != 2 {
		t.Errorf("the record has %d lines, want the header and one game", len(l))
	}
}

func TestModifiedBuildIsWarnedAbout(t *testing.T) {
	t.Parallel()
	const warning = "Built from code that matches no commit: this run cannot be tied to a version."
	args := []string{"-games", "1", "-seed", "1", "random", "random", "random", "random"}

	modified := testBuild
	modified.Modified = true
	if r := runArgs(t, modified, args...); r.err != nil {
		t.Fatal(r.err)
	} else if l := lines(r.stdout.String()); len(l) == 0 || l[0] != warning {
		t.Errorf("the first line of standard output is not the warning:\n%s", r.stdout.String())
	}

	if r := runArgs(t, testBuild, args...); r.err != nil {
		t.Fatal(r.err)
	} else if strings.Contains(r.stdout.String()+r.stderr.String(), "matches no commit") {
		t.Errorf("a warning for a build that is not modified:\n%s", r.stdout.String())
	}
}

func TestCancelledRunWritesTheHeaderOnly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "run.jsonl")
	var r result
	r.err = run(ctx, []string{"-o", path, "-games", "1", "-seed", "1", "random", "random", "random", "random"}, &r.stdout, &r.stderr, testBuild)
	if r.err == nil {
		t.Fatal("run returned no error")
	}
	if !errors.Is(r.err, context.Canceled) {
		t.Errorf("error %v does not wrap context.Canceled", r.err)
	}
	if l := recordLines(t, path); len(l) != 1 {
		t.Fatalf("the record has %d lines, want the header only", len(l))
	}
	if h := headerOf(t, path); h.Seed != 1 {
		t.Errorf("header = %+v", h)
	}
	if r.stdout.Len() != 0 {
		t.Errorf("standard output is not empty:\n%s", r.stdout.String())
	}
}

func TestBuildFrom(t *testing.T) {
	t.Parallel()
	setting := func(k, v string) debug.BuildSetting { return debug.BuildSetting{Key: k, Value: v} }
	tests := []struct {
		name     string
		arch     string
		settings []debug.BuildSetting
		want     simulator.Build
	}{
		{"clean", "amd64", []debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "false")},
			simulator.Build{Commit: "abc", Modified: false, Go: "go1.x", Arch: "amd64"}},
		{"modified", "amd64", []debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "true")},
			simulator.Build{Commit: "abc", Modified: true, Go: "go1.x", Arch: "amd64"}},
		{"no vcs settings", "amd64", nil,
			simulator.Build{Commit: "", Modified: true, Go: "go1.x", Arch: "amd64"}},
		{"level on amd64", "amd64", []debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "false"), setting("GOAMD64", "v3")},
			simulator.Build{Commit: "abc", Modified: false, Go: "go1.x", Arch: "amd64/v3"}},
		{"no level", "arm64", []debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "false")},
			simulator.Build{Commit: "abc", Modified: false, Go: "go1.x", Arch: "arm64"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := buildFrom("go1.x", tt.arch, tt.settings); got != tt.want {
				t.Errorf("buildFrom = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWorkersDoNotChangeTheRecord(t *testing.T) {
	t.Parallel()
	args := func(workers string) []string {
		return []string{"-workers", workers, "-games", "8", "-seed", "3", "reckoner:SampleDeals=0", "random", "random", "random"}
	}
	one, onePath := runRecorded(t, testBuild, args("1")...)
	four, fourPath := runRecorded(t, testBuild, args("4")...)
	if one.err != nil || four.err != nil {
		t.Fatalf("errors: %v, %v", one.err, four.err)
	}
	if !slices.Equal(recordLines(t, onePath), recordLines(t, fourPath)) {
		t.Error("-workers 1 and -workers 4 wrote different records")
	}
}

func TestLastLineNamesTheWorkersUsed(t *testing.T) {
	t.Parallel()
	// Four random players have one seating, so -games 6 is 6 games.
	players := []string{"-games", "6", "-seed", "1", "random", "random", "random", "random"}
	byDefault := fmt.Sprintf("; %d workers;", min(runtime.GOMAXPROCS(0), 6))
	if runtime.GOMAXPROCS(0) == 1 {
		byDefault = "; 1 worker;"
	}
	tests := []struct {
		name  string
		flags []string
		want  string
	}{
		{"default", nil, byDefault},
		{"one", []string{"-workers", "1"}, "; 1 worker;"},
		{"more than the games", []string{"-workers", "50"}, "; 6 workers;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, testBuild, append(tt.flags, players...)...)
			if r.err != nil {
				t.Fatal(r.err)
			}
			l := lines(r.stdout.String())
			if last := l[len(l)-1]; !strings.Contains(last, tt.want) {
				t.Errorf("last line %q does not contain %q", last, tt.want)
			}
		})
	}
}

func TestUsageListsTheRecordFileNeighboursAndBids(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-h")
	if !errors.Is(r.err, flag.ErrHelp) {
		t.Fatalf("-h returned %v", r.err)
	}
	for _, want := range []string{"-o FILE", "-neighbours", "simulator bids"} {
		if !strings.Contains(r.stderr.String(), want) {
			t.Errorf("usage does not list %q:\n%s", want, r.stderr.String())
		}
	}
}
