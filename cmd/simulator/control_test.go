package main

import (
	"bytes"
	"context"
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

// The check is played as asked, and a modified build is warned of apart from
// its result.
func TestControlPrintsTheResultAsAsked(t *testing.T) {
	t.Parallel()
	specs := []string{"p1=reckoner:SampleDeals=0", "p2=random", "p2=random", "p2=random"}
	result, err := simulator.Control(context.Background(), testBuild, playersFor(t, specs...), 12345, 6, 6, 2)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := result.Print(&want); err != nil {
		t.Fatal(err)
	}
	modified := testBuild
	modified.Modified = true
	r := runArgs(t, modified, append([]string{"control", "-runs", "6", "-games", "6", "-seed", "12345"}, specs...)...)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.stdout.String() != want.String() {
		t.Errorf("standard output:\n%s\nwant:\n%s", r.stdout.String(), want.String())
	}
	if !strings.Contains(r.stderr.String(), "matches no commit") {
		t.Errorf("a modified build is not warned of:\n%s", r.stderr.String())
	}
}

func TestControlRefusesFourCopies(t *testing.T) {
	t.Parallel()
	if r := runArgs(t, testBuild, "control", "random", "random", "random", "random"); r.err == nil {
		t.Error("control returned no error")
	}
}
