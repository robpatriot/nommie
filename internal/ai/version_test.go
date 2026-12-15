package ai_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

func TestPersonalitiesAreAtTheirVersions(t *testing.T) {
	want := map[string]engine.AIVersion{
		"reckoner":   {Major: 1, Minor: 0},
		"strategist": {Major: 1, Minor: 3},
		"tactician":  {Major: 1, Minor: 4},
		"heuristic":  {Major: 1, Minor: 1},
		"random":     {Major: 1, Minor: 0},
	}
	personalities := ai.Personalities()
	if len(personalities) != len(want) {
		t.Fatalf("personalities = %v, want %d of them", personalities, len(want))
	}
	for _, p := range personalities {
		got, ok := ai.Version(p)
		if !ok {
			t.Errorf("personality %q has no version", p)
			continue
		}
		if got != want[p] {
			t.Errorf("personality %q is at %+v, want %+v", p, got, want[p])
		}
	}
}

func TestVersionOfAnUnknownPersonalityReportsNone(t *testing.T) {
	for _, p := range []string{"", "nobody", "RECKONER"} {
		if _, ok := ai.Version(p); ok {
			t.Errorf("personality %q has a version", p)
		}
	}
}

func TestDefaultCarriesItsPersonalitysVersion(t *testing.T) {
	d := ai.Default()
	want, ok := ai.Version(d.Personality)
	if !ok {
		t.Fatalf("the default personality %q has no version", d.Personality)
	}
	if d.Version != want {
		t.Errorf("the default carries %+v, want %+v", d.Version, want)
	}
}
