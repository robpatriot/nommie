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
	path := filepath.Join(t.TempDir(), name)
	r := runArgs(t, build, append([]string{"-o", path}, args...)...)
	if r.err != nil {
		t.Fatal(r.err)
	}
	return path
}

var (
	baselineArgs  = []string{"-games", "8", "-seed", "1", "a=reckoner:SampleDeals=0", "random", "random", "random"}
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

func TestCompareRefusesARecordCutShort(t *testing.T) {
	t.Parallel()
	first := writeRecord(t, testBuild, "first.jsonl", baselineArgs...)
	second := writeRecord(t, testBuild, "second.jsonl", candidateArgs...)
	l := recordLines(t, second)
	if err := os.WriteFile(second, []byte(strings.Join(l[:len(l)-1], "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := runArgs(t, testBuild, "compare", first, second)
	if r.err == nil || r.stdout.Len() != 0 {
		t.Errorf("error %v, standard output:\n%s", r.err, r.stdout.String())
	}
}
