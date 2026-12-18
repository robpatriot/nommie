package simulator_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

// Criterion 18: every personality's label is a kind, with or without a label
// of its own.
func TestEveryPersonalityIsAKind(t *testing.T) {
	t.Parallel()
	for _, kind := range ai.Personalities() {
		p, err := simulator.ParsePlayer(kind)
		if err != nil {
			t.Fatalf("ParsePlayer(%q): %v", kind, err)
		}
		if p.Kind != kind || p.Label != "" || p.Name != kind {
			t.Errorf("ParsePlayer(%q) = %+v", kind, p)
		}
		labelled, err := simulator.ParsePlayer("a=" + kind)
		if err != nil {
			t.Fatalf("ParsePlayer(a=%s): %v", kind, err)
		}
		if labelled.Kind != kind || labelled.Label != "a" || labelled.Name != "a="+kind {
			t.Errorf("ParsePlayer(a=%s) = %+v", kind, labelled)
		}
	}
}

// Criterion 18: a game of any kind can be played from its header.
func TestAGameOfEachKindIsPlayed(t *testing.T) {
	t.Parallel()
	for _, kind := range ai.Personalities() {
		spec := kind
		if kind == simulator.KindReckoner {
			// The test is of the simulator; sampling would only slow it.
			spec += ":SampleDeals=0"
		}
		var players [engine.Seats]simulator.Player
		for i := range players {
			players[i] = parse(t, spec)
		}
		h, err := simulator.NewHeader(testBuild, players, 1, 1)
		if err != nil {
			t.Fatalf("%s: NewHeader: %v", kind, err)
		}
		g, err := simulator.Play(h, 0)
		if err != nil {
			t.Fatalf("%s: Play: %v", kind, err)
		}
		if g.Faults != nil {
			t.Errorf("%s: faults %v", kind, *g.Faults)
		}
	}
}

// Criterion 19: only reckoner takes settings.
func TestOnlyReckonerTakesSettings(t *testing.T) {
	t.Parallel()
	for _, kind := range ai.Personalities() {
		if kind == simulator.KindReckoner {
			continue
		}
		for _, spec := range []string{kind + ":X=1", "a=" + kind + ":X=1", kind + ":"} {
			_, err := simulator.ParsePlayer(spec)
			if err == nil {
				t.Errorf("ParsePlayer(%q) succeeded", spec)
				continue
			}
			if !strings.Contains(err.Error(), "no settings") {
				t.Errorf("ParsePlayer(%q) error %q does not say the kind has no settings", spec, err)
			}
		}
	}
	if _, err := simulator.ParsePlayer("reckoner:RuffVoid=0.5"); err != nil {
		t.Errorf("reckoner with a setting: %v", err)
	}
}

// Criterion 20: an unknown kind is named and every kind is listed.
func TestUnknownKindNamesItAndListsTheKinds(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{"zzzkind", "a=zzzkind", "zzzkind:X=1", "Random"} {
		_, err := simulator.ParsePlayer(spec)
		if err == nil {
			t.Errorf("ParsePlayer(%q) succeeded", spec)
			continue
		}
		kind := spec
		if _, after, found := strings.Cut(spec, "="); found {
			kind = after
		}
		kind, _, _ = strings.Cut(kind, ":")
		msg := err.Error()
		if !strings.Contains(msg, kind) {
			t.Errorf("ParsePlayer(%q) error %q does not name %q", spec, msg, kind)
		}
		for _, k := range ai.Personalities() {
			if !strings.Contains(msg, k) {
				t.Errorf("ParsePlayer(%q) error %q does not list %q", spec, msg, k)
			}
		}
	}
}
