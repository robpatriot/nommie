// Package simulator plays whole games between AI players in memory and
// records how they ended. It is the measuring tool for work on the players.
//
// It implements no rule and makes no choice for a player: games start and
// moves are applied through the engine, and every move is made by the AI
// package's turn function, as the server's are.
//
// A game is a pure function of the run's header and the game's number, so a
// run can be repeated and any game of it replayed.
package simulator

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
)

// Kinds of player.
const (
	KindRandom   = "random"
	KindReckoner = "reckoner"
)

// Player is one of the four players named for a run.
type Player struct {
	// Name is the player as it was named on the command line.
	Name string `json:"name"`
	// Label tells apart two players of one configuration, so that a player
	// can be seated against a copy of itself as a different player. It is
	// empty for a player named without one.
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
	// Settings is every setting of a Reckoner, the defaults included, so
	// that a record still says what was played after the defaults change. It
	// is nil for a kind that has none.
	Settings *reckoner.Settings `json:"settings,omitempty"`
}

// ParsePlayer reads a player as it is named on the command line: an
// optional label and "=", a kind, and for a Reckoner any settings that
// differ from the defaults, as in "a=reckoner:SideLength=0.6,RuffVoid=0.5". Each
// setting is named by its field in reckoner.Settings; what a field means is the AI
// package's business.
func ParsePlayer(spec string) (Player, error) {
	// An "=" after the first ":" belongs to a setting, not to a label.
	label, body, labelled := strings.Cut(spec, "=")
	if colon := strings.Index(spec, ":"); !labelled || colon >= 0 && colon < len(label) {
		label, body = "", spec
	} else if !validLabel(label) {
		return Player{}, fmt.Errorf("player %q: a label is one or more letters and digits, not %q", spec, label)
	}
	player, err := parseBody(body)
	if err != nil {
		return Player{}, fmt.Errorf("player %q: %w", spec, err)
	}
	player.Name = spec
	player.Label = label
	return player, nil
}

// parseBody reads a player named without a label.
func parseBody(spec string) (Player, error) {
	kind, overrides, hasOverrides := strings.Cut(spec, ":")
	switch kind {
	case KindRandom:
		if hasOverrides {
			return Player{}, errors.New("the random player has no settings")
		}
		return Player{Kind: KindRandom}, nil
	case KindReckoner:
		settings := reckoner.DefaultSettings()
		if hasOverrides {
			if err := override(&settings, overrides); err != nil {
				return Player{}, err
			}
		}
		return Player{Kind: KindReckoner, Settings: &settings}, nil
	}
	return Player{}, fmt.Errorf("unknown kind %q; the kinds are %s and %s", kind, KindRandom, KindReckoner)
}

// validLabel reports whether a label is one or more ASCII letters and
// digits.
func validLabel(label string) bool {
	if label == "" {
		return false
	}
	for _, r := range label {
		letter := 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
		digit := '0' <= r && r <= '9'
		if !letter && !digit {
			return false
		}
	}
	return true
}

// override sets the fields named in a list such as "SideLength=0.6,RuffVoid=0.5".
// The list is turned into a JSON object and decoded over the settings, so a
// field keeps its own type and a value of the wrong type is an error. A name
// must be a field's exactly: the decoder alone would also take one that
// differs in case, and two spellings of one field would then both be set.
func override(settings *reckoner.Settings, list string) error {
	known := make(map[string]bool)
	for field := range reflect.TypeFor[reckoner.Settings]().Fields() {
		known[field.Name] = true
	}
	fields := make(map[string]json.RawMessage)
	for pair := range strings.SplitSeq(list, ",") {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "" || value == "" {
			return fmt.Errorf("setting %q is not name=value", pair)
		}
		if !known[name] {
			return fmt.Errorf("no setting is named %q", name)
		}
		if _, twice := fields[name]; twice {
			return fmt.Errorf("setting %s is given twice", name)
		}
		// A null would decode as no change and pass for a setting made.
		if !json.Valid([]byte(value)) || value == "null" {
			return fmt.Errorf("setting %s: %q is not a value", name, value)
		}
		fields[name] = json.RawMessage(value)
	}
	object, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(object, settings); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	return nil
}

// same reports whether two players are one configuration under one label,
// however each was named. Two such players are copies: seating them the
// other way round is the same arrangement.
func (p Player) same(other Player) bool {
	return p.Label == other.Label && p.plays(other)
}

// plays reports whether two players have one kind and the same settings,
// whatever their labels: a label changes nothing in play.
func (p Player) plays(other Player) bool {
	if p.Kind != other.Kind || (p.Settings == nil) != (other.Settings == nil) {
		return false
	}
	return p.Settings == nil || *p.Settings == *other.Settings
}

// seated returns the player to hand to the turn function, or nil for the
// random player, which the seat's labels already name. A header may have
// been read from a record, so the player is checked here and not trusted.
func (p Player) seated() (ai.Player, error) {
	if p.Label != "" && !validLabel(p.Label) {
		return nil, fmt.Errorf("player %q: %q is not a label", p.Name, p.Label)
	}
	switch {
	case p.Kind == KindRandom && p.Settings == nil:
		return nil, nil
	case p.Kind == KindReckoner && p.Settings != nil:
		return reckoner.New(*p.Settings), nil
	case p.Kind == KindRandom || p.Kind == KindReckoner:
		return nil, fmt.Errorf("player %q: a %s player's settings are wrong", p.Name, p.Kind)
	}
	return nil, fmt.Errorf("player %q: unknown kind %q", p.Name, p.Kind)
}
