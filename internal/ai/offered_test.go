package ai_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
)

// Criterion 1.
func TestOfferedListsTheOfferedPersonalitiesInOrder(t *testing.T) {
	t.Parallel()
	want := []ai.Offer{
		{Personality: "reckoner", Name: "Reckoner", Difficulties: []string{"strong"}},
		{Personality: "strategist", Name: "Strategist", Difficulties: []string{"strong"}},
		{Personality: "tactician", Name: "Tactician", Difficulties: []string{"strong"}},
		{Personality: "heuristic", Name: "Heuristic", Difficulties: []string{"strong"}},
		{Personality: "random", Name: "Random", Difficulties: []string{"strong", "medium", "weak"}},
	}
	if got := ai.Offered(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Offered = %+v, want %+v", got, want)
	}
}

// Criterion 2.
func TestOffersIsTrueForExactlyTheOfferedPairs(t *testing.T) {
	t.Parallel()
	offered := map[[2]string]bool{}
	for _, o := range ai.Offered() {
		for _, d := range o.Difficulties {
			offered[[2]string{o.Personality, d}] = true
		}
	}
	labels := append(ai.Personalities(), "", "nonsense", "RECKONER")
	levels := append(ai.Difficulties(), "", "nonsense")
	for _, p := range labels {
		for _, d := range levels {
			if got, want := ai.Offers(p, d), offered[[2]string{p, d}]; got != want {
				t.Errorf("Offers(%q, %q) = %v, want %v", p, d, got, want)
			}
		}
	}
}

// Criterion 3.
func TestDefaultIsTheFirstOfferAtItsFirstDifficulty(t *testing.T) {
	t.Parallel()
	first := ai.Offered()[0]
	d := ai.Default()
	if d.Personality != first.Personality || d.Difficulty != first.Difficulties[0] {
		t.Fatalf("Default = %q/%q, want %q/%q", d.Personality, d.Difficulty, first.Personality, first.Difficulties[0])
	}
	if v, _ := ai.Version(first.Personality); d.Version != v {
		t.Fatalf("Default version = %+v, want %+v", d.Version, v)
	}
}

// Criterion 4.
func TestNameOfEveryPersonalityAndNoOtherText(t *testing.T) {
	t.Parallel()
	names := map[string]string{}
	for _, o := range ai.Offered() {
		names[o.Personality] = o.Name
	}
	for _, p := range ai.Personalities() {
		got, ok := ai.Name(p)
		if !ok || got == "" || got != names[p] {
			t.Errorf("Name(%q) = %q, %v", p, got, ok)
		}
	}
	if n, _ := ai.Name("reckoner"); n != "Reckoner" {
		t.Errorf("Name(reckoner) = %q", n)
	}
	if n, _ := ai.Name("random"); n != "Random" {
		t.Errorf("Name(random) = %q", n)
	}
	for _, p := range []string{"", "nobody", "Reckoner", "RANDOM", " random"} {
		if got, ok := ai.Name(p); ok || got != "" {
			t.Errorf("Name(%q) = %q, %v; want empty, false", p, got, ok)
		}
	}
}

// Criterion 5.
func TestPlayerOfEveryPersonalityAndNoOtherText(t *testing.T) {
	t.Parallel()
	for _, p := range ai.Personalities() {
		if got, ok := ai.PlayerOf(p); !ok || got == nil {
			t.Errorf("PlayerOf(%q) = %v, %v", p, got, ok)
		}
	}
	for _, p := range []string{"", "nobody", "Reckoner"} {
		if got, ok := ai.PlayerOf(p); ok || got != nil {
			t.Errorf("PlayerOf(%q) = %v, %v; want nil, false", p, got, ok)
		}
	}
}

// Criterion 6, and Personalities as the labels of Offered.
func TestEveryPersonalityHasAVersionAndIsOffered(t *testing.T) {
	t.Parallel()
	offered := ai.Offered()
	labels := ai.Personalities()
	if len(labels) != len(offered) {
		t.Fatalf("%d labels, %d offers", len(labels), len(offered))
	}
	for i, p := range labels {
		if offered[i].Personality != p {
			t.Errorf("Personalities()[%d] = %q, Offered()[%d] = %q", i, p, i, offered[i].Personality)
		}
		v, ok := ai.Version(p)
		if !ok || v.Major < 1 {
			t.Errorf("Version(%q) = %+v, %v; want a major of 1 at least", p, v, ok)
		}
		if len(offered[i].Difficulties) < 1 {
			t.Errorf("%q is offered at no difficulty", p)
		}
	}
}

// Criterion 7.
func TestOfferedReturnsACopy(t *testing.T) {
	t.Parallel()
	want := ai.Offered()
	got := ai.Offered()
	for i := range got {
		got[i].Personality = "changed"
		got[i].Name = "changed"
		for j := range got[i].Difficulties {
			got[i].Difficulties[j] = "changed"
		}
		got[i].Difficulties = append(got[i].Difficulties, "extra")
	}
	got[0] = ai.Offer{}
	if again := ai.Offered(); !reflect.DeepEqual(again, want) {
		t.Fatalf("Offered changed after a caller changed a result: %+v, want %+v", again, want)
	}
	if !ai.Offers("random", "weak") || slices.Contains(ai.Personalities(), "changed") {
		t.Fatal("what ai offers changed after a caller changed a result")
	}
}
