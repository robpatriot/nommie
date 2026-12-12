package main

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

func playersFor(t *testing.T, specs ...string) [engine.Seats]simulator.Player {
	t.Helper()
	var players [engine.Seats]simulator.Player
	for i, spec := range specs {
		p, err := simulator.ParsePlayer(spec)
		if err != nil {
			t.Fatal(err)
		}
		players[i] = p
	}
	return players
}

// numbers returns the fields of a line that are whole numbers, in order.
func numbers(line string) []int {
	var out []int
	for _, field := range strings.Fields(line) {
		if n, err := strconv.Atoi(field); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// The report, the decision times and the closing line go to
// standard error, in that order, after the warning of a modified build; the
// record alone is on standard output.
func TestRunWritesReportThenDecisionTimesThenClosingLine(t *testing.T) {
	t.Parallel()
	const first, second = "p1=rule", "p2=random"
	specs := []string{first, second, second, second}
	modified := testBuild
	modified.Modified = true
	r := runArgs(t, modified, append([]string{"-games", "4", "-seed", "5", "-workers", "2"}, specs...)...)
	if r.err != nil {
		t.Fatal(r.err)
	}

	for n, line := range lines(r.stdout.String()) {
		if !strings.HasPrefix(line, "{") || !strings.HasSuffix(line, "}") {
			t.Errorf("standard output line %d is not part of the record: %q", n, line)
		}
	}

	h := headerOf(t, r)
	_, timing, err := simulator.Run(context.Background(), h, io.Discard, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(timing.Players) != 2 {
		t.Fatalf("%d timings", len(timing.Players))
	}

	errLines := lines(r.stderr.String())
	firstNamed, lastFirst, lastSecond, both := -1, -1, -1, -1
	for i, line := range errLines {
		hasFirst, hasSecond := strings.Contains(line, first), strings.Contains(line, second)
		if (hasFirst || hasSecond) && firstNamed < 0 {
			firstNamed = i
		}
		if hasFirst && hasSecond && both < 0 {
			both = i
		}
		if hasFirst && !hasSecond {
			lastFirst = i
		}
		if hasSecond && !hasFirst {
			lastSecond = i
		}
	}
	if !strings.Contains(errLines[0], "matches no commit") {
		t.Errorf("the first line of standard error is not the warning of a modified build: %q", errLines[0])
	}
	if firstNamed < 1 {
		t.Fatalf("no line names a player after the warning:\n%s", r.stderr.String())
	}
	// The table of decision times is the last place the players are named:
	// one row for each, with its decisions, in the order of the standings.
	if both < 0 || both > lastFirst {
		t.Errorf("the decision times do not come after the report:\n%s", r.stderr.String())
	}
	if lastFirst >= lastSecond {
		t.Errorf("the decision times are not in the order of the standings:\n%s", r.stderr.String())
	}
	for i, row := range []int{lastFirst, lastSecond} {
		if row < 0 {
			t.Fatalf("no row of decision times for player %d:\n%s", i, r.stderr.String())
		}
		found := false
		for _, n := range numbers(errLines[row]) {
			found = found || n == timing.Players[i].Decisions
		}
		if !found {
			t.Errorf("the row %q does not give %d decisions", errLines[row], timing.Players[i].Decisions)
		}
	}
	// The closing line is after the table and carries the seed.
	if last := errLines[len(errLines)-1]; lastSecond >= len(errLines)-1 || !strings.Contains(last, "5") {
		t.Errorf("the last line %q is not a closing line after the decision times", last)
	}
}

func controlArgs(extra ...string) []string {
	return append(extra, "p1=random", "p2=random", "p2=random", "p2=random")
}

// A control check writes its counts, and no record, to standard output.
func TestControlWritesCountsToStandardOutput(t *testing.T) {
	t.Parallel()
	const runs, games, seed = 6, 6, 12345
	players := playersFor(t, "p1=random", "p2=random", "p2=random", "p2=random")
	want, err := simulator.Control(context.Background(), testBuild, players, seed, runs, games, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want.Games != 8 {
		t.Fatalf("a cycle of 4 rounds 6 games to %d", want.Games)
	}

	modified := testBuild
	modified.Modified = true
	r := runArgs(t, modified, controlArgs("control", "-runs", "6", "-games", "6", "-seed", "12345", "-workers", "2")...)
	if r.err != nil {
		t.Fatal(r.err)
	}
	out := r.stdout.String()

	if strings.Contains(out, `"format"`) || strings.Contains(out, `"game"`) {
		t.Errorf("a record is on standard output:\n%s", out)
	}
	for _, name := range []string{"p1=random", "p2=random"} {
		if !strings.Contains(out, name) {
			t.Errorf("standard output does not name %q:\n%s", name, out)
		}
	}
	// The runs, the games in each run after rounding, and the seed.
	all := numbers(out)
	for _, n := range []int{runs, want.Games, seed} {
		found := false
		for _, m := range all {
			found = found || m == n
		}
		if !found {
			t.Errorf("standard output does not give %d:\n%s", n, out)
		}
	}
	// The table has a row for the pair holding its six counts in order.
	counts := []int{
		want.Pairs[0].Score.Above, want.Pairs[0].Score.Zero, want.Pairs[0].Score.Below,
		want.Pairs[0].Wins.Above, want.Pairs[0].Wins.Zero, want.Pairs[0].Wins.Below,
	}
	found := false
	for _, line := range lines(out) {
		if strings.Contains(line, "p1=random") && strings.Contains(line, "p2=random") {
			got := numbers(line)
			found = found || (len(got) >= 6 && equalInts(got[len(got)-6:], counts))
		}
	}
	if !found {
		t.Errorf("no row gives the counts %v for the pair:\n%s", counts, out)
	}
	hasExpectation := false
	for _, line := range lines(out) {
		hasExpectation = hasExpectation || (strings.Contains(line, "95") && strings.Contains(line, "100"))
	}
	if !hasExpectation {
		t.Errorf("no line says the same players should contain zero in about 95 runs of 100:\n%s", out)
	}
	if strings.Contains(out, "not valid for comparison") {
		t.Errorf("a run without faults is marked:\n%s", out)
	}
	if !strings.Contains(r.stderr.String(), "matches no commit") {
		t.Errorf("the warning of a modified build is not on standard error:\n%s", r.stderr.String())
	}
	if strings.Contains(out, "matches no commit") {
		t.Errorf("the warning of a modified build is on standard output:\n%s", out)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestControlRunsDefaultToOneHundred(t *testing.T) {
	t.Parallel()
	byDefault := runArgs(t, testBuild, controlArgs("control", "-games", "4", "-seed", "9")...)
	named := runArgs(t, testBuild, controlArgs("control", "-runs", "100", "-games", "4", "-seed", "9")...)
	if byDefault.err != nil || named.err != nil {
		t.Fatalf("errors: %v, %v", byDefault.err, named.err)
	}
	if byDefault.stdout.String() != named.stdout.String() {
		t.Errorf("default runs differ from -runs 100:\n%s\n%s", byDefault.stdout.String(), named.stdout.String())
	}
}

func TestControlWorkersDoNotChangeTheCounts(t *testing.T) {
	t.Parallel()
	one := runArgs(t, testBuild, controlArgs("control", "-runs", "8", "-games", "4", "-seed", "3", "-workers", "1")...)
	four := runArgs(t, testBuild, controlArgs("control", "-runs", "8", "-games", "4", "-seed", "3", "-workers", "4")...)
	if one.err != nil || four.err != nil {
		t.Fatalf("errors: %v, %v", one.err, four.err)
	}
	if one.stdout.String() != four.stdout.String() {
		t.Errorf("-workers 1 and -workers 4 gave different output:\n%s\n%s", one.stdout.String(), four.stdout.String())
	}
}

// A drawn seed is printed, so that the check can be repeated.
func TestControlPrintsADrawnSeed(t *testing.T) {
	t.Parallel()
	args := controlArgs("control", "-runs", "20", "-games", "4")
	first := runArgs(t, testBuild, args...)
	if first.err != nil {
		t.Fatal(first.err)
	}
	var seed string
	for _, field := range strings.Fields(first.stdout.String()) {
		if len(field) >= 6 {
			if _, err := strconv.ParseUint(field, 10, 64); err == nil {
				seed = field
			}
		}
	}
	if seed == "" {
		t.Fatalf("no seed is printed:\n%s", first.stdout.String())
	}
	again := runArgs(t, testBuild, controlArgs("control", "-runs", "20", "-games", "4", "-seed", seed)...)
	if again.err != nil {
		t.Fatal(again.err)
	}
	if again.stdout.String() != first.stdout.String() {
		t.Errorf("repeating with -seed %s gave different output:\n%s\n%s", seed, first.stdout.String(), again.stdout.String())
	}
}

func TestControlRefusesWhatIsNotACheck(t *testing.T) {
	t.Parallel()
	tests := map[string][]string{
		"four copies":          {"control", "rule", "rule", "rule", "rule"},
		"four labelled copies": {"control", "a=rule", "a=rule", "a=rule", "a=rule"},
		"four random copies":   {"control", "random", "random", "random", "random"},
		"zero runs":            controlArgs("control", "-runs", "0"),
		"negative runs":        controlArgs("control", "-runs", "-1"),
		"runs not a number":    controlArgs("control", "-runs", "x"),
		"no players":           {"control"},
		"three players":        {"control", "a=random", "b=random", "b=random"},
		"five players":         append(controlArgs("control"), "random"),
		"unknown player":       {"control", "a=random", "b=random", "b=random", "other"},
		"malformed label":      {"control", "a-b=random", "b=random", "b=random", "b=random"},
		"bad settings":         {"control", "a=random", "b=rule:Nonexistent=1", "b=random", "b=random"},
		"zero workers":         controlArgs("control", "-workers", "0"),
		"zero games":           controlArgs("control", "-games", "0"),
		"unknown flag":         controlArgs("control", "-bogus"),
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runArgs(t, testBuild, args...)
			if r.err == nil {
				t.Error("control returned no error")
			}
			if r.stdout.Len() != 0 {
				t.Errorf("standard output is not empty:\n%s", r.stdout.String())
			}
		})
	}
}

func TestControlStoppedByAnInterruptIsAnError(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	err := run(ctx, controlArgs("control", "-runs", "5", "-games", "4", "-seed", "1"), &stdout, &stderr, testBuild)
	if err == nil {
		t.Error("control returned no error after an interrupt")
	}
}

// Any first argument but control starts an ordinary run.
func TestAFirstArgumentOtherThanControlIsARun(t *testing.T) {
	t.Parallel()
	r := runArgs(t, testBuild, "-games", "4", "-seed", "5", "a=rule", "random", "random", "random")
	if r.err != nil {
		t.Fatal(r.err)
	}
	h := headerOf(t, r)
	if h.Players[0].Label != "a" || h.Games != 4 || h.Seed != 5 {
		t.Errorf("header = %+v", h)
	}
	if got := len(lines(r.stdout.String())); got != h.Games+1 {
		t.Errorf("standard output has %d lines, want the record of %d games", got, h.Games)
	}
}
