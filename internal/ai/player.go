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

	"github.com/robpatriot/nommie/internal/ai/heuristic"
	"github.com/robpatriot/nommie/internal/ai/random"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/ai/strategist"
	"github.com/robpatriot/nommie/internal/ai/tactician"
	"github.com/robpatriot/nommie/internal/engine"
)

// Personalities named by code outside this package. A personality gets a
// constant only when such code names it; the table is where each is defined.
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

var difficulties = [...]string{Strong, Medium, Weak}

// personality is everything the framework knows of one personality.
type personality struct {
	label  string // as stored for a seat
	name   string // as people read it
	player Player
	// levels are the difficulties it is offered at, strongest first. There
	// is one at least: a personality a host may not choose has no use.
	levels []string
	// version is shown to players beside the seat. A change to how the
	// personality plays raises it: the minor for a refinement, the major for
	// a different player.
	version engine.AIVersion
}

// table holds every personality in the order to offer them, the default
// first. It is the one place a personality is added.
var table = []personality{
	{
		label:  Reckoner,
		name:   "Reckoner",
		player: reckoner.New(reckoner.DefaultSettings()),
		// Strong only, since a weaker Reckoner is not built and a seat
		// labelled as one would play at full strength.
		levels:  []string{Strong},
		version: engine.AIVersion{Major: 2, Minor: 0},
	},
	{
		label:  "strategist",
		name:   "Strategist",
		player: strategist.Player{},
		// Strong only, as for Reckoner: no weaker Strategist is built.
		levels:  []string{Strong},
		version: engine.AIVersion{Major: 1, Minor: 3},
	},
	{
		label:  "tactician",
		name:   "Tactician",
		player: tactician.Player{},
		// Strong only, as for Reckoner: no weaker Tactician is built.
		levels:  []string{Strong},
		version: engine.AIVersion{Major: 1, Minor: 4},
	},
	{
		label:  "heuristic",
		name:   "Heuristic",
		player: heuristic.Player{},
		// Strong only, as for Reckoner: no weaker Heuristic is built.
		levels:  []string{Strong},
		version: engine.AIVersion{Major: 1, Minor: 1},
	},
	{
		label:   Random,
		name:    "Random",
		player:  random.Player{},
		levels:  []string{Strong, Medium, Weak},
		version: engine.AIVersion{Major: 1, Minor: 0},
	},
}

// lookup returns the table's entry for a label, and false for a label that
// is no personality.
func lookup(label string) (personality, bool) {
	i := slices.IndexFunc(table, func(p personality) bool { return p.label == label })
	if i < 0 {
		return personality{}, false
	}
	return table[i], true
}

// Offer is a personality a host may choose and the difficulties it is
// offered at.
type Offer struct {
	Personality  string   // the stored label
	Name         string   // as people read it
	Difficulties []string // strongest first
}

// Offered returns every personality a host may choose, in the order to offer
// them, the default first.
func Offered() []Offer {
	offers := make([]Offer, len(table))
	for i, p := range table {
		offers[i] = Offer{Personality: p.label, Name: p.name, Difficulties: slices.Clone(p.levels)}
	}
	return offers
}

// Personalities returns the labels of the personalities a host may choose, in
// the order to offer them.
func Personalities() []string {
	labels := make([]string, len(table))
	for i, p := range table {
		labels[i] = p.label
	}
	return labels
}

// Difficulties returns the difficulties a host may choose, strongest first.
func Difficulties() []string {
	return slices.Clone(difficulties[:])
}

// Offers reports whether a host may choose this personality at this
// difficulty for a seat.
func Offers(personality, difficulty string) bool {
	p, ok := lookup(personality)
	return ok && slices.Contains(p.levels, difficulty)
}

// Name returns a personality's name as people read it, and false for a label
// that is no personality.
func Name(personality string) (string, bool) {
	p, ok := lookup(personality)
	return p.name, ok
}

// PlayerOf returns the player of a personality, and false for a label that is
// no personality.
func PlayerOf(personality string) (Player, bool) {
	p, ok := lookup(personality)
	return p.player, ok
}

// Version returns the current version of a personality, and false for a
// personality that does not exist.
func Version(personality string) (engine.AIVersion, bool) {
	p, ok := lookup(personality)
	return p.version, ok
}

// Default returns the AI player that a seat gets when nothing else is chosen:
// the first personality offered, at the first of its difficulties. It is also
// the player that takes over the seat of a human who leaves a started game.
// It carries its personality's current version.
func Default() engine.AI {
	first := table[0]
	return engine.AI{Personality: first.label, Difficulty: first.levels[0], Version: first.version}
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
	if player, known := PlayerOf(seat.Personality); known {
		return player
	}
	return table[0].player
}
