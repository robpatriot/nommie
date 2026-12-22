package ai

import (
	"math/rand/v2"
	"slices"
	"strings"
)

// names is the pool an AI seat's name is drawn from. A name is drawn at
// random, so it says nothing about how the seat plays. The names are proper
// names, the same in every language, and short enough for a seat's plate.
var names = [...]string{
	"Ada", "Grace", "Hedy", "Katherine", "Margaret",
	"Dorothy", "Radia", "Frances", "Betty", "Joan",
	"Alan", "Charles", "Konrad", "Claude", "Dennis",
	"Seymour", "Tommy", "Maurice", "Herman", "Edsger",
	"ELIZA", "Ava", "Samantha", "Mother", "Holly",
	"HAL", "Joshua", "Marvin", "Kryten", "Robby",
	"ENIAC", "UNIVAC", "Colossus", "Deep Thought", "Orac",
	"Zen", "GERTY", "K9", "Deep Blue", "Pascal",
}

// Names returns the pool an AI seat's name is drawn from.
func Names() []string {
	return slices.Clone(names[:])
}

// DrawName returns a name from the pool that matches none of taken without
// regard to case, chosen among the free names with one call to rng: a clash
// never leads to drawing again. A table shows only a handful of names, far
// fewer than the pool holds, so a name is always free; none free is a fault
// in the caller.
func DrawName(taken []string, rng *rand.Rand) string {
	free := make([]string, 0, len(names))
	for _, name := range names {
		if !slices.ContainsFunc(taken, func(t string) bool { return strings.EqualFold(t, name) }) {
			free = append(free, name)
		}
	}
	if len(free) == 0 {
		panic("ai: every name in the pool is taken")
	}
	return free[rng.IntN(len(free))]
}
