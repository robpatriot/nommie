package ai_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

func TestEveryPersonalityIsAtVersionOnePointZero(t *testing.T) {
	personalities := ai.Personalities()
	if len(personalities) == 0 {
		t.Fatal("no personalities are offered")
	}
	for _, p := range personalities {
		got, ok := ai.Version(p)
		if !ok {
			t.Errorf("personality %q has no version", p)
			continue
		}
		if want := (engine.AIVersion{Major: 1, Minor: 0}); got != want {
			t.Errorf("personality %q is at %+v, want %+v", p, got, want)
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
