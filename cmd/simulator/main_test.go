package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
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

func headerOf(t *testing.T, r *result) simulator.Header {
	t.Helper()
	l := lines(r.stdout.String())
	if len(l) == 0 {
		t.Fatal("nothing on standard output")
	}
	var h simulator.Header
	if err := json.Unmarshal([]byte(l[0]), &h); err != nil {
		t.Fatalf("decoding the first line %q: %v", l[0], err)
	}
	return h
}

func TestRecordGoesToStdoutAndSummaryToStderr(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-games", "4", "-seed", "5", "rule", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	h := headerOf(t, r)
	if h.Build != testBuild {
		t.Errorf("header build = %+v, want %+v", h.Build, testBuild)
	}
	if h.Format != simulator.Format || h.Games != 4 {
		t.Errorf("header = %+v", h)
	}
	out := lines(r.stdout.String())
	if len(out) != h.Games+1 {
		t.Fatalf("stdout has %d lines, want %d", len(out), h.Games+1)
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

	errLines := lines(r.stderr.String())
	if len(errLines) == 0 {
		t.Fatal("nothing on standard error")
	}
	for _, name := range []string{"rule", "random"} {
		if !strings.Contains(r.stderr.String(), name) {
			t.Errorf("the summary does not name %q:\n%s", name, r.stderr.String())
		}
	}
	if last := errLines[len(errLines)-1]; !strings.Contains(last, "5") {
		t.Errorf("last line %q does not give the seed", last)
	}
	if strings.Contains(r.stderr.String(), `"format"`) {
		t.Errorf("the record reached standard error:\n%s", r.stderr.String())
	}
}

func TestExplicitSeedIsHonoured(t *testing.T) {
	t.Parallel()
	for _, seed := range []uint64{0, 7} {
		args := []string{"-games", "1", "-seed", strconv.FormatUint(seed, 10), "random", "random", "random", "random"}
		a, b := runArgs(t, testBuild, args...), runArgs(t, testBuild, args...)
		if a.err != nil || b.err != nil {
			t.Fatalf("errors: %v, %v", a.err, b.err)
		}
		if got := headerOf(t, a).Seed; got != seed {
			t.Errorf("-seed %d gave header seed %d", seed, got)
		}
		if a.stdout.String() != b.stdout.String() {
			t.Errorf("-seed %d: two runs wrote different records", seed)
		}
	}
}

func TestDrawnSeed(t *testing.T) {
	t.Parallel()
	args := []string{"-games", "1", "random", "random", "random", "random"}
	var seeds [2]uint64
	for i := range seeds {
		r := runArgs(t, testBuild, args...)
		if r.err != nil {
			t.Fatal(r.err)
		}
		seeds[i] = headerOf(t, r).Seed
		if seeds[i] >= 1<<53 {
			t.Errorf("drawn seed %d is not below 2^53", seeds[i])
		}
		l := lines(r.stderr.String())
		if last := l[len(l)-1]; !strings.Contains(last, strconv.FormatUint(seeds[i], 10)) {
			t.Errorf("last line %q does not give the seed %d", last, seeds[i])
		}
	}
	if seeds[0] == seeds[1] {
		t.Errorf("two runs drew the same seed %d", seeds[0])
	}
}

func TestBadArgumentsWriteNoRecord(t *testing.T) {
	t.Parallel()
	tests := map[string][]string{
		"no players":        {},
		"three players":     {"random", "random", "random"},
		"five players":      {"random", "random", "random", "random", "random"},
		"unknown player":    {"random", "random", "random", "other"},
		"bad settings":      {"random", "random", "random", "rule:Nonexistent=1"},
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
			r := runArgs(t, testBuild, args...)
			if r.err == nil {
				t.Error("run returned no error")
			}
			if r.stdout.Len() != 0 {
				t.Errorf("standard output is not empty:\n%s", r.stdout.String())
			}
		})
	}
}

func TestModifiedBuildIsWarnedAbout(t *testing.T) {
	t.Parallel()
	const warning = "matches no commit"
	args := []string{"-games", "1", "-seed", "1", "random", "random", "random", "random"}

	modified := testBuild
	modified.Modified = true
	if r := runArgs(t, modified, args...); r.err != nil {
		t.Fatal(r.err)
	} else if !strings.Contains(r.stderr.String(), warning) {
		t.Errorf("no warning for a modified build:\n%s", r.stderr.String())
	}

	if r := runArgs(t, testBuild, args...); r.err != nil {
		t.Fatal(r.err)
	} else if strings.Contains(r.stderr.String(), warning) {
		t.Errorf("a warning for a build that is not modified:\n%s", r.stderr.String())
	}
}

func TestCancelledRunWritesTheHeaderOnly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var r result
	r.err = run(ctx, []string{"-games", "1", "-seed", "1", "random", "random", "random", "random"}, &r.stdout, &r.stderr, testBuild)
	if r.err == nil {
		t.Fatal("run returned no error")
	}
	if !errors.Is(r.err, context.Canceled) {
		t.Errorf("error %v does not wrap context.Canceled", r.err)
	}
	if l := lines(r.stdout.String()); len(l) != 1 {
		t.Fatalf("stdout has %d lines, want the header only:\n%s", len(l), r.stdout.String())
	}
	if h := headerOf(t, &r); h.Seed != 1 {
		t.Errorf("header = %+v", h)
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
		return []string{"-workers", workers, "-games", "8", "-seed", "3", "rule", "random", "random", "random"}
	}
	one, four := runArgs(t, testBuild, args("1")...), runArgs(t, testBuild, args("4")...)
	if one.err != nil || four.err != nil {
		t.Fatalf("errors: %v, %v", one.err, four.err)
	}
	if one.stdout.String() != four.stdout.String() {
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
			l := lines(r.stderr.String())
			if last := l[len(l)-1]; !strings.Contains(last, tt.want) {
				t.Errorf("last line %q does not contain %q", last, tt.want)
			}
		})
	}
}
