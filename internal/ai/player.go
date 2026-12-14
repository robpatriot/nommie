// Package ai holds the AI players. It owns what a personality and a
// difficulty mean and which exist; the engine stores both for a seat as
// labels it never interprets.
//
// The package is pure: a player sees only the engine's view for its seat and
// takes its randomness only from the generator it is given, so a game replays
// identically.
package ai

import (
	"math/rand/v2"
	"slices"

	"github.com/robpatriot/nommie/internal/engine"
)

// Personalities.
const (
	// Reckoner is the strong player.
	Reckoner = "reckoner"
	// Random chooses among the legal moves with equal chance.
	Random = "random"
)

// Difficulties. Strong is a personality at its best.
const (
	Strong = "strong"
	Medium = "medium"
	Weak   = "weak"
)

// players maps each personality to its player.
var players = map[string]Player{
	Reckoner: NewReckonerPlayer(DefaultSettings()),
	Random:   randomPlayer{},
}

// personalities lists the personalities in the order to offer them, the
// default first.
var personalities = [...]string{Reckoner, Random}

// levels gives the difficulties each personality is offered at. Reckoner is
// offered at strong only, since a weaker Reckoner is not built and a seat
// labelled as one would play at full strength.
var levels = map[string][]string{
	Reckoner: {Strong},
	Random:   {Strong, Medium, Weak},
}

var difficulties = [...]string{Strong, Medium, Weak}

// Personalities returns the personalities a host may choose, in the order to
// offer them.
func Personalities() []string {
	return slices.Clone(personalities[:])
}

// Difficulties returns the difficulties a host may choose, strongest first.
func Difficulties() []string {
	return slices.Clone(difficulties[:])
}

// Offers reports whether a host may choose this personality at this
// difficulty for a seat.
func Offers(personality, difficulty string) bool {
	return slices.Contains(levels[personality], difficulty)
}

// Default returns the AI player that a seat gets when nothing else is chosen.
// It is also the player that takes over the seat of a human who leaves a
// started game. The setup page's "Add AI player" names the same player
// itself, since the API refuses an unspecified personality; a new default
// changes it there too.
func Default() engine.AI {
	return engine.AI{Personality: Reckoner, Difficulty: Strong}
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
