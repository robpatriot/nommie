package ai_test

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
)

// Criterion 1.
func TestThePoolHoldsFortyDistinctShortNames(t *testing.T) {
	t.Parallel()
	pool := ai.Names()
	if len(pool) != 40 {
		t.Fatalf("the pool holds %d names, want 40", len(pool))
	}
	seen := map[string]string{}
	for _, name := range pool {
		if name == "" {
			t.Error("the pool holds an empty name")
		}
		if n := utf8.RuneCountInString(name); n > 12 {
			t.Errorf("%q has %d characters, want at most 12", name, n)
		}
		if name != strings.TrimSpace(name) {
			t.Errorf("%q has a leading or trailing space", name)
		}
		folded := strings.ToLower(name)
		if other, dup := seen[folded]; dup {
			t.Errorf("%q and %q are equal without regard to case", name, other)
		}
		seen[folded] = name
	}
}

// caseVariant returns name in upper case, in lower case or as it is, by mode,
// so that taken names need not match the pool's spelling.
func caseVariant(name string, mode int) string {
	switch mode % 3 {
	case 0:
		return strings.ToUpper(name)
	case 1:
		return strings.ToLower(name)
	}
	return name
}

// Criteria 2 and 3: the name drawn is in the pool and is none of the names
// taken, without regard to case; non-pool names and empty strings taken change
// nothing; and a name is found while any is free.
func TestADrawReturnsAFreePoolName(t *testing.T) {
	t.Parallel()
	pool := ai.Names()
	rapid.Check(t, func(t *rapid.T) {
		indexes := rapid.SliceOfNDistinct(rapid.IntRange(0, len(pool)-1), 0, len(pool)-1, rapid.ID[int]).Draw(t, "taken from the pool")
		var taken []string
		blocked := map[string]bool{}
		for _, i := range indexes {
			taken = append(taken, caseVariant(pool[i], rapid.IntRange(0, 2).Draw(t, "case")))
			blocked[pool[i]] = true
		}
		// Not in the pool by construction, so they free nothing and block
		// nothing.
		taken = append(taken, rapid.SliceOf(rapid.StringMatching(`x-[a-z]{0,6}`)).Draw(t, "others")...)
		for range rapid.IntRange(0, 3).Draw(t, "empties") {
			taken = append(taken, "")
		}
		taken = rapid.Permutation(taken).Draw(t, "order")

		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(t, "seed 1"), rapid.Uint64().Draw(t, "seed 2")))
		got := ai.DrawName(taken, rng)
		if !slices.Contains(pool, got) {
			t.Fatalf("%q is not in the pool", got)
		}
		if blocked[got] {
			t.Fatalf("%q was drawn though it is taken (taken: %q)", got, taken)
		}
	})
}

// Criterion 3: with every name but one taken, that one comes out, whatever
// case the others were taken in.
func TestADrawWithOneNameFreeReturnsIt(t *testing.T) {
	t.Parallel()
	pool := ai.Names()
	for free, want := range pool {
		for mode := range 3 {
			var taken []string
			for i, name := range pool {
				if i != free {
					taken = append(taken, caseVariant(name, mode))
				}
			}
			rng := rand.New(rand.NewPCG(uint64(free), uint64(mode)))
			if got := ai.DrawName(taken, rng); got != want {
				t.Errorf("with every name but %q taken (mode %d), the draw gave %q", want, mode, got)
			}
		}
	}
}

// Criterion 3: every free name can come out. With a seeded generator and many
// draws, each of the free names does, and no taken one.
func TestEveryFreeNameComesOutOverManyDraws(t *testing.T) {
	t.Parallel()
	pool := ai.Names()
	for _, taken := range [][]string{
		nil,
		{"ada", "HAL", "Deep Thought"},
		{"Zen"},
	} {
		rng := rand.New(rand.NewPCG(1, 2))
		seen := map[string]bool{}
		for range 3000 {
			seen[ai.DrawName(taken, rng)] = true
		}
		for _, name := range pool {
			isTaken := slices.ContainsFunc(taken, func(t string) bool { return strings.EqualFold(t, name) })
			switch {
			case isTaken && seen[name]:
				t.Errorf("%q was drawn though taken (taken: %q)", name, taken)
			case !isTaken && !seen[name]:
				t.Errorf("%q never came out in 3000 draws (taken: %q)", name, taken)
			}
		}
	}
}

// Criterion 4.
func TestTheSameSeedAndTakenNamesGiveTheSameName(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		taken := rapid.SliceOfN(rapid.SampledFrom(ai.Names()), 0, 5).Draw(t, "taken")
		a, b := rapid.Uint64().Draw(t, "seed 1"), rapid.Uint64().Draw(t, "seed 2")
		first := ai.DrawName(taken, rand.New(rand.NewPCG(a, b)))
		second := ai.DrawName(taken, rand.New(rand.NewPCG(a, b)))
		if first != second {
			t.Fatalf("one seed and one list gave %q and then %q", first, second)
		}
	})
}
