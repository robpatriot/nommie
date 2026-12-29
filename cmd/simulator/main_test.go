package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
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

// Standard output holds the line that marks a modified build, the report,
// the bid table with no cut, the decision times and the closing line, each
// table after a blank line; the neighbours come between the report and the
// bid table only when asked for.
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

func TestBuildFrom(t *testing.T) {
	t.Parallel()
	setting := func(k, v string) debug.BuildSetting { return debug.BuildSetting{Key: k, Value: v} }
	tests := []struct {
		name     string
		arch     string
		settings []debug.BuildSetting
		want     simulator.Build
	}{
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

// A mistyped command does not cost the record already kept in the file it
// names.
func TestARefusedRunLeavesAnExistingRecordAlone(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "run.jsonl")
	const kept = "kept\n"
	if err := os.WriteFile(path, []byte(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := runArgs(t, testBuild, "-o", path, "random", "random", "random", "other"); r.err == nil {
		t.Error("run returned no error")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != kept {
		t.Errorf("the file holds %q (%v), want it unchanged", got, err)
	}
}
