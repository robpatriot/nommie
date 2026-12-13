package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

// writeRecord plays a run with the program and keeps its record in a file
// of the test's own, returning the file's path.
func writeRecord(t *testing.T, build simulator.Build, name string, args ...string) string {
	t.Helper()
	r := runArgs(t, build, args...)
	if r.err != nil {
		t.Fatal(r.err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, r.stdout.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var (
	baselineArgs  = []string{"-games", "8", "-seed", "1", "a=rule", "random", "random", "random"}
	candidateArgs = []string{"-games", "8", "-seed", "1", "a=random", "random", "random", "random"}
)

// expectedComparison is the comparison of two headers built from games
// played directly, as the records should hold them.
func expectedComparison(t *testing.T, build simulator.Build, first, second []string) string {
	t.Helper()
	headerOf := func(args []string) simulator.Header {
		t.Helper()
		h, err := simulator.NewHeader(build, playersFor(t, args[4:]...), 1, 8)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a, b := headerOf(first), headerOf(second)
	c, err := simulator.NewComparison(a, b)
	if err != nil {
		t.Fatal(err)
	}
	for n := range a.Games {
		ga, err := simulator.Play(a, n)
		if err != nil {
			t.Fatal(err)
		}
		gb, err := simulator.Play(b, n)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Add(ga, gb); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := c.Print(&out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCompareWritesTheComparison(t *testing.T) {
	t.Parallel()
	first := writeRecord(t, testBuild, "first.jsonl", baselineArgs...)
	second := writeRecord(t, testBuild, "second.jsonl", candidateArgs...)
	// The program's own build is not consulted: a different one changes
	// nothing.
	other := simulator.Build{Commit: "fedcba", Go: "go-other", Arch: "arch-other", Modified: true}
	r := runArgs(t, other, "compare", first, second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.stderr.Len() != 0 {
		t.Errorf("standard error is not empty:\n%s", r.stderr.String())
	}
	want := expectedComparison(t, testBuild, baselineArgs, candidateArgs)
	if got := r.stdout.String(); got != want {
		t.Errorf("standard output:\n%s\nwant:\n%s", got, want)
	}
	if l := lines(r.stdout.String()); len(l) == 0 || l[0] != "8 games; seed 1" {
		t.Errorf("first line is not the count of games and the seed:\n%s", r.stdout.String())
	}
}

func TestCompareMarksUnversionedRuns(t *testing.T) {
	t.Parallel()
	modified := testBuild
	modified.Modified = true
	first := writeRecord(t, modified, "first.jsonl", baselineArgs...)
	second := writeRecord(t, modified, "second.jsonl", candidateArgs...)
	r := runArgs(t, testBuild, "compare", first, second)
	if r.err != nil {
		t.Fatal(r.err)
	}
	l := lines(r.stdout.String())
	if len(l) == 0 || !strings.Contains(l[0], "matches no commit") {
		t.Errorf("first line does not mark the runs as unversioned:\n%s", r.stdout.String())
	}
}

func TestCompareRefusesWithoutOutput(t *testing.T) {
	t.Parallel()
	first := writeRecord(t, testBuild, "first.jsonl", baselineArgs...)
	second := writeRecord(t, testBuild, "second.jsonl", candidateArgs...)
	otherSeed := writeRecord(t, testBuild, "seed.jsonl", "-games", "8", "-seed", "2", "a=random", "random", "random", "random")

	recordText, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	keep := func(name, content string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	all := lines(string(recordText))
	// The last game is missing: everything else of both records reads.
	shortened := keep("short.jsonl", strings.Join(all[:len(all)-1], "\n")+"\n")
	badHeader := keep("bad.jsonl", "not a record\n")
	missing := filepath.Join(t.TempDir(), "missing.jsonl")

	tests := map[string]struct {
		args []string
		want string
	}{
		"first unreadable":  {[]string{missing, second}, missing},
		"second unreadable": {[]string{first, missing}, missing},
		"first bad header":  {[]string{badHeader, second}, badHeader},
		"second bad header": {[]string{first, badHeader}, badHeader},
		"second cut short":  {[]string{first, shortened}, shortened},
		"first cut short":   {[]string{shortened, first}, shortened},
		"runs do not match": {[]string{first, otherSeed}, "seeds differ"},
		"no player differs": {[]string{second, second}, "no player differs"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, testBuild, append([]string{"compare"}, test.args...)...)
			if r.err == nil {
				t.Fatal("run returned no error")
			}
			if !strings.Contains(r.err.Error(), test.want) {
				t.Errorf("error %q does not contain %q", r.err, test.want)
			}
			if r.stdout.Len() != 0 {
				t.Errorf("standard output is not empty:\n%s", r.stdout.String())
			}
		})
	}
}

func TestCompareNeedsTwoRecords(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{}, {"one"}, {"one", "two", "three"}} {
		r := runArgs(t, testBuild, append([]string{"compare"}, args...)...)
		if r.err == nil {
			t.Errorf("compare with %d arguments returned no error", len(args))
		}
		if !strings.Contains(r.stderr.String(), "usage: simulator compare") {
			t.Errorf("compare with %d arguments printed no usage:\n%s", len(args), r.stderr.String())
		}
		if r.stdout.Len() != 0 {
			t.Errorf("standard output is not empty:\n%s", r.stdout.String())
		}
	}
}

func TestUsageListsCompare(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild)
	if r.err == nil {
		t.Fatal("run with no arguments returned no error")
	}
	if !strings.Contains(r.stderr.String(), "simulator compare") {
		t.Errorf("usage does not list compare:\n%s", r.stderr.String())
	}
}
