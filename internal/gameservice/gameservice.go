// Package gameservice runs each operation on a game as one transaction
// (D-17). It is the only code that opens a transaction for a game: it loads
// the game, asks the engine, and stores what the engine answered. It works
// out no rule of its own.
package gameservice

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// MaxNameLength is the most characters a game's name may have (D-27).
const MaxNameLength = 40

// ErrNoVersion is returned when a change to a game does not say which
// version of the game it was based on. Such a request is malformed (D-17).
var ErrNoVersion = errors.New("the change names no version of the game")

// VersionConflictError: the change was based on a version of the game that
// is no longer current, so it was not made.
type VersionConflictError struct {
	Sent    int64
	Current int64
}

func (e VersionConflictError) Error() string {
	return fmt.Sprintf("the change was based on version %d of the game, which is at version %d", e.Sent, e.Current)
}

// InvalidNameError: the game's name is empty or too long once trimmed.
type InvalidNameError struct {
	Length int // in characters
}

func (e InvalidNameError) Error() string {
	return fmt.Sprintf("a game's name has 1 to %d characters, not %d", MaxNameLength, e.Length)
}

// UnknownAIError: the AI package offers no such player for a seat.
type UnknownAIError struct {
	Personality string
	Difficulty  string
}

func (e UnknownAIError) Error() string {
	return fmt.Sprintf("no AI player %q at difficulty %q", e.Personality, e.Difficulty)
}

// Service runs the operations on games.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// New returns a service that keeps its games in the pool's database.
func New(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

// Created is a game that was just created, in its lobby.
type Created struct {
	ID      storage.GameID
	Version int64
}

// Change is the outcome of an operation that may change a game.
type Change struct {
	// Version is the game's version after the operation. It is the version
	// before it when nothing changed, and zero when the game was deleted.
	Version int64
	// Events says what happened, in order. It is empty when nothing changed.
	Events []engine.Event
	// Deleted is set when the change emptied a lobby of humans, which
	// deletes the game (D-24).
	Deleted bool
}

// Viewed is a game as one person may see it.
type Viewed struct {
	Name    string
	Version int64
	View    engine.View
}

// CreateGame stores a new game in its lobby, with host seated as its host.
// The name is trimmed.
func (s *Service) CreateGame(ctx context.Context, host engine.PlayerID, name string) (Created, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return Created{}, InvalidNameError{Length: n}
	}
	// The seed decides every deal of the game. The engine generates no
	// randomness, so it is drawn here, once. rand.Read never fails.
	var seed engine.Seed
	_, _ = rand.Read(seed[:])
	lobby, err := engine.NewLobby(seed, host)
	if err != nil {
		return Created{}, fmt.Errorf("creating a game: %w", err)
	}

	var created Created
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		game, err := storage.CreateGame(ctx, tx, name, lobby)
		created = Created{ID: game.ID, Version: game.Version}
		return err
	})
	if err != nil {
		return Created{}, fmt.Errorf("creating a game: %w", err)
	}
	return created, nil
}

// ChangeTable makes player's change to who is at the game's table. version
// is the version of the game the change was based on.
//
// A leave from a started game is given the AI package's default player to
// play the seat, whatever the action carried (D-25).
func (s *Service) ChangeTable(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.TableAction) (Change, error) {
	change, err := s.change(ctx, id, &version, func(state engine.State) (engine.State, []engine.Event, error) {
		// Checked here and not before the transaction, so that a request
		// with no version, a stale one or a missing game is refused for
		// that first, as every other is (D-17).
		switch a := action.(type) {
		case engine.Leave:
			a.StandIn = ai.Default()
			action = a
		case engine.AddAI:
			if err := offered(a.AI); err != nil {
				return nil, nil, err
			}
		case engine.ChangeAI:
			if err := offered(a.AI); err != nil {
				return nil, nil, err
			}
		case engine.Join, engine.TakeAISeat, engine.TakeSeatBack, engine.SetReady,
			engine.RemoveAI, engine.RemovePlayer, engine.StartGame:
		}
		return engine.ApplyTable(state, player, action)
	})
	if err != nil {
		return Change{}, fmt.Errorf("changing the table of game %d: %w", id, err)
	}
	return change, nil
}

func offered(seat engine.AI) error {
	if !ai.Offers(seat.Personality, seat.Difficulty) {
		return UnknownAIError{Personality: seat.Personality, Difficulty: seat.Difficulty}
	}
	return nil
}

// Move makes player's move in the card game: a bid, a choice of trump or a
// card. version is the version of the game the move was based on.
func (s *Service) Move(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.Action) (Change, error) {
	if player <= 0 {
		return Change{}, fmt.Errorf("moving in game %d: invalid player id %d", id, player)
	}
	change, err := s.change(ctx, id, &version, func(state engine.State) (engine.State, []engine.Event, error) {
		// The engine takes a seat, and this is the only way to one (D-17).
		seat, seated := engine.ViewerFor(state, player).Seat()
		if !seated {
			return nil, nil, engine.NotSeatedError{Player: player}
		}
		return engine.Apply(state, seat, action)
	})
	if err != nil {
		return Change{}, fmt.Errorf("moving in game %d: %w", id, err)
	}
	return change, nil
}

// AIMove makes the move of the AI player whose turn it is. If no AI player is
// to act it changes nothing, which is not an error: a second attempt at the
// same move finds it made (D-32).
func (s *Service) AIMove(ctx context.Context, id storage.GameID) (Change, error) {
	var fault error
	change, err := s.change(ctx, id, nil, func(state engine.State) (engine.State, []engine.Event, error) {
		turn, err := ai.TakeTurn(state)
		if errors.Is(err, ai.ErrNotAITurn) {
			return state, nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		fault = turn.Fault
		return turn.State, turn.Events, nil
	})
	if err != nil {
		return Change{}, fmt.Errorf("making an AI move in game %d: %w", id, err)
	}
	if fault != nil {
		s.log.ErrorContext(ctx, "an AI player failed and a legal move was played for it",
			"game", int64(id), "error", fault)
	}
	return change, nil
}

// View returns the game as player may see it. Anyone may view a game; only
// a player in a seat is shown a hand, and only their own (D-25).
func (s *Service) View(ctx context.Context, id storage.GameID, player engine.PlayerID) (Viewed, error) {
	if player <= 0 {
		return Viewed{}, fmt.Errorf("viewing game %d: invalid player id %d", id, player)
	}
	var viewed Viewed
	// The game is read in several queries with no lock. Repeatable read
	// gives them all one moment of the database, so a move that commits
	// part-way through cannot show in some and not in others (D-17).
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		game, err := storage.Load(ctx, tx, id)
		if err != nil {
			return err
		}
		viewed = Viewed{
			Name:    game.Name,
			Version: game.Version,
			View:    engine.ViewFor(game.State, engine.ViewerFor(game.State, player)),
		}
		return nil
	})
	if err != nil {
		return Viewed{}, fmt.Errorf("viewing game %d: %w", id, err)
	}
	return viewed, nil
}

// change runs the steps every change to a game shares (D-17): lock the game,
// check the version, ask the engine through apply, store the answer. version
// is nil for a change the server makes from the state it has just loaded.
func (s *Service) change(ctx context.Context, id storage.GameID, version *int64, apply func(engine.State) (engine.State, []engine.Event, error)) (Change, error) {
	if version != nil && *version == 0 {
		return Change{}, ErrNoVersion
	}
	var change Change
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		game, err := storage.LoadForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if version != nil && *version != game.Version {
			return VersionConflictError{Sent: *version, Current: game.Version}
		}
		after, events, err := apply(game.State)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			// Nothing happened, so nothing is stored and the version
			// stays: it moves only when the game changes.
			change = Change{Version: game.Version}
			return nil
		}
		if lobby, ok := after.(engine.Lobby); ok && lobby.Empty() {
			// The last human left the lobby. It goes in the same
			// transaction, so an empty lobby is never there to be found.
			change = Change{Events: events, Deleted: true}
			return storage.DeleteGame(ctx, tx, id)
		}
		saved, err := storage.Save(ctx, tx, game, after, events)
		change = Change{Version: saved.Version, Events: events}
		return err
	})
	if err != nil {
		return Change{}, err
	}
	return change, nil
}
