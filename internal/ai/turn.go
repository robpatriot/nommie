package ai

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"

	"github.com/robpatriot/nommie/internal/engine"
)

// ErrNotAITurn is returned by TakeTurn when the move due is not an AI
// player's: a human is to act, or nobody is.
var ErrNotAITurn = errors.New("not an AI player's turn")

// Turn is the result of an AI player's move.
type Turn struct {
	State  engine.State
	Events []engine.Event
	// Fault is set when the player failed to give a legal move and a
	// fallback was played in its place. The turn was still taken.
	Fault error
}

// TakeTurn makes the move of the AI player whose turn it is and returns the
// state after it. The same state always gives the same move.
//
// A fault in a player never stops the game: if the player panics or gives a
// move the engine refuses, a legal move is played for it and the fault is
// reported in the result.
func TakeTurn(state engine.State) (Turn, error) {
	return TakeTurnWith(state, [engine.Seats]Player{})
}

// TakeTurnWith is TakeTurn with the players of some seats given directly:
// the move of a seat is made by its entry in players, or, where that is nil,
// by the player its labels name. It is how a player that no label describes,
// such as one built from its own settings, is put in a seat. The seat must
// still hold an AI player in the state, whatever its labels say.
//
// The same state and the same players always give the same move, provided
// each player is itself repeatable.
func TakeTurnWith(state engine.State, players [engine.Seats]Player) (Turn, error) {
	return takeTurn(state, func(seat engine.Seat, labels engine.AI) Player {
		if player := players[seat]; player != nil {
			return player
		}
		return playerFor(labels)
	})
}

// Due reports whether the move due is an AI player's, which is when TakeTurn
// has a move to make.
func Due(state engine.State) bool {
	_, _, _, due := toAct(state)
	return due
}

// toAct returns the AI player whose move is due, with its seat and its game.
func toAct(state engine.State) (engine.Seat, engine.Game, engine.AI, bool) {
	seat, due := engine.ToAct(state)
	game, started := gameOf(state)
	if !due || !started {
		return 0, engine.Game{}, engine.AI{}, false
	}
	occupant, isAI := game.Seats[seat].(engine.AI)
	return seat, game, occupant, isAI
}

func takeTurn(state engine.State, pick func(engine.Seat, engine.AI) Player) (Turn, error) {
	seat, game, occupant, due := toAct(state)
	if !due {
		return Turn{}, ErrNotAITurn
	}

	// The player is given the view for its seat and nothing else. The game's
	// seed, which decides every deal, stays on this side of the call.
	view := engine.ViewFor(state, engine.SeatViewer(seat))
	rng := rand.New(rand.NewChaCha8(decisionSeed(game.Seed, seat, view)))

	action, fault := decide(pick(seat, occupant), view, rng)
	if fault == nil {
		next, events, err := engine.Apply(state, seat, action)
		if err == nil {
			return Turn{State: next, Events: events}, nil
		}
		fault = fmt.Errorf("player's move %+v refused: %w", action, err)
	}

	legal := engine.LegalActions(state)
	if len(legal) == 0 {
		return Turn{}, fmt.Errorf("taking AI turn for seat %d: no legal move", seat)
	}
	next, events, err := engine.Apply(state, seat, legal[0])
	if err != nil {
		return Turn{}, fmt.Errorf("taking AI turn for seat %d: applying fallback: %w", seat, err)
	}
	return Turn{State: next, Events: events, Fault: fault}, nil
}

// decide asks the player for the move the view calls for. A panic in the
// player is returned as an error.
func decide(player Player, view engine.View, rng *rand.Rand) (action engine.Action, err error) {
	defer func() {
		if r := recover(); r != nil {
			action, err = nil, fmt.Errorf("player panicked: %v", r)
		}
	}()
	switch v := view.(type) {
	case engine.BiddingView:
		return engine.Bid{Tricks: player.Bid(v, rng)}, nil
	case engine.TrumpSelectionView:
		return engine.ChooseTrump{Trump: player.ChooseTrump(v, rng)}, nil
	case engine.PlayingView:
		return engine.PlayCard{Card: player.PlayCard(v, rng)}, nil
	case engine.PregameView, engine.FinishedView, engine.AbandonedView:
	}
	return nil, fmt.Errorf("no move to make in a %T", view)
}

// gameOf returns the game a state belongs to, or false for an unstarted game,
// which has none yet.
func gameOf(state engine.State) (engine.Game, bool) {
	switch s := state.(type) {
	case engine.Bidding:
		return s.Game, true
	case engine.TrumpSelection:
		return s.Game, true
	case engine.Playing:
		return s.Game, true
	case engine.Finished:
		return s.Game, true
	case engine.Abandoned:
		return s.Game, true
	case engine.Pregame:
	}
	return engine.Game{}, false
}

// decisionSeed returns the seed for one decision, derived from the game's
// seed and the decision's place in the game. Each decision gets its own, so a
// move does not depend on how many random numbers earlier moves drew, and
// two attempts at the same move agree.
func decisionSeed(game engine.Seed, seat engine.Seat, view engine.View) [32]byte {
	var round, trick int
	switch v := view.(type) {
	case engine.BiddingView:
		round = v.Number
	case engine.TrumpSelectionView:
		round = v.Number
	case engine.PlayingView:
		round, trick = v.Number, len(v.Tricks)
	case engine.PregameView, engine.FinishedView, engine.AbandonedView:
	}
	// A seat makes at most one move of each kind in a trick, so these four
	// values name a decision uniquely within a game.
	h := sha256.New()
	h.Write([]byte("nommie/ai/decision/v1"))
	h.Write(game[:])
	h.Write([]byte{byte(view.Phase()), byte(round), byte(trick), byte(seat)})
	return [32]byte(h.Sum(nil))
}
