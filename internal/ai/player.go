// Package ai holds the AI players. It owns what a personality and a
// difficulty mean and which exist; the engine stores both for a seat as
// labels it never interprets.
//
// The package is pure: a player sees only the engine's view for its seat and
// takes its randomness only from the generator it is given, so a game replays
// identically.
package ai

import (
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/robpatriot/nommie/internal/engine"
)

// Personalities.
const (
	// Random chooses among the legal moves with equal chance.
	Random = "random"
)

// Difficulties. Strong is a personality at its best.
const (
	Strong = "strong"
	Medium = "medium"
	Weak   = "weak"
)

// players maps each personality to its player. It is the only statement of
// which personalities exist.
var players = map[string]Player{
	Random: randomPlayer{},
}

var difficulties = [...]string{Strong, Medium, Weak}

// Personalities returns the personalities a host may choose, in the order to
// offer them.
func Personalities() []string {
	return slices.Sorted(maps.Keys(players))
}

// Difficulties returns the difficulties a host may choose, strongest first.
func Difficulties() []string {
	return slices.Clone(difficulties[:])
}

// Offers reports whether a host may choose this personality at this
// difficulty for a seat.
func Offers(personality, difficulty string) bool {
	_, known := players[personality]
	return known && slices.Contains(difficulties[:], difficulty)
}

// Default returns the AI player that a seat gets when nothing else is chosen.
// It is also the player that takes over the seat of a human who leaves a
// started game.
func Default() engine.AI {
	return engine.AI{Personality: Random, Difficulty: Strong}
}

// Player decides the moves of one seat. Each method is called only when the
// view's seat is the one to act, and must return one of the options the view
// offers. A player keeps nothing between calls: whatever it needs is in the
// view, and any chance it uses comes from rng.
type Player interface {
	Bid(view engine.BiddingView, rng *rand.Rand) int
	ChooseTrump(view engine.TrumpSelectionView, rng *rand.Rand) engine.Trump
	PlayCard(view engine.PlayingView, rng *rand.Rand) engine.Card
}

// playerFor returns the player for a seat's labels. A stored game may carry a
// personality that has since been renamed or dropped; such a seat is played
// by the default personality.
func playerFor(seat engine.AI) Player {
	if player, known := players[seat.Personality]; known {
		return player
	}
	return players[Default().Personality]
}
