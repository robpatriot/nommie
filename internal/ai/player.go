// Package ai is the framework of the AI players: it takes an AI player's
// turn, and owns what a personality and a difficulty mean and which exist;
// the engine stores both for a seat as labels it never interprets.
//
// Each player is a package of its own under this one, such as
// internal/ai/reckoner and internal/ai/random, and what the players share is
// in internal/ai/toolkit. A player imports neither this package nor another
// player.
//
// The packages are pure: a player sees only the engine's view for its seat
// and takes its randomness only from the generator it is given, so a game
// replays identically.
package ai

import (
	"math/rand/v2"
	"slices"

	"github.com/robpatriot/nommie/internal/ai/random"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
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
	Reckoner: reckoner.New(reckoner.DefaultSettings()),
	Random:   random.Player{},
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

// versions gives the current version of each personality, which players see
// beside the seat. A change to how a personality plays raises its version:
// the minor for a refinement, the major for a different player.
var versions = map[string]engine.AIVersion{
	Reckoner: {Major: 1, Minor: 0},
	Random:   {Major: 1, Minor: 0},
}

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

// Version returns the current version of a personality, and false for a
// personality that does not exist.
func Version(personality string) (engine.AIVersion, bool) {
	version, ok := versions[personality]
	return version, ok
}

// Default returns the AI player that a seat gets when nothing else is chosen.
// It is also the player that takes over the seat of a human who leaves a
// started game. It carries its personality's current version. The setup
// page's "Add AI player" names the same player itself, since the API refuses
// an unspecified personality; a new default changes it there too.
func Default() engine.AI {
	return engine.AI{Personality: Reckoner, Difficulty: Strong, Version: versions[Reckoner]}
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
