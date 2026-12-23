// Package gameservice runs each operation on a game as one transaction.
// It is the only code that opens a transaction for a game: it loads
// the game, asks the engine, and stores what the engine answered. It works
// out no rule of play. The rules it decides are who may delete a game, who
// may rename it and how many games a person may be in, which are about what
// the site keeps.
package gameservice

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	mathrand "math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// MaxNameLength is the most characters a game's name may have.
const MaxNameLength = 40

// MaxLiveGames is the most live games a person may be in: games not yet
// started or in progress in which a seat is theirs. A seat they left in a
// started game counts, because they may take it back at any time.
const MaxLiveGames = 20

// ErrNoVersion is returned when a change to a game does not say which
// version of the game it was based on. Such a request is malformed.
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

// InvalidNameError: the game's name is too long once trimmed, or holds a
// control character.
type InvalidNameError struct {
	Length  int // in characters
	Control bool
}

func (e InvalidNameError) Error() string {
	if e.Control {
		return "a game's name holds no control character"
	}
	return fmt.Sprintf("a game's name has at most %d characters, not %d", MaxNameLength, e.Length)
}

// TooManyGamesError: the person is in MaxLiveGames live games, and may
// neither create another nor take a seat in one.
type TooManyGamesError struct{}

func (TooManyGamesError) Error() string {
	return fmt.Sprintf("a person may be in at most %d live games", MaxLiveGames)
}

// ErrNotHost is returned when someone other than the host asks to delete a
// game.
var ErrNotHost = errors.New("only the host may delete the game")

// GameOverError: the game is finished or abandoned, and its host may no
// longer delete it.
type GameOverError struct {
	Phase engine.Phase
}

func (e GameOverError) Error() string {
	return fmt.Sprintf("a game in phase %d cannot be deleted by its host", e.Phase)
}

// UnknownAIError: the AI package offers no such player for a seat.
type UnknownAIError struct {
	Personality string
	Difficulty  string
}

// quotedLabelLimit is the most of a personality's label the error's text
// quotes. The label is the client's text, and the text reaches the log.
const quotedLabelLimit = 32

func (e UnknownAIError) Error() string {
	label := e.Personality
	if len(label) > quotedLabelLimit {
		label = label[:quotedLabelLimit]
	}
	return fmt.Sprintf("no AI player %q at difficulty %q", label, e.Difficulty)
}

// AINotOfferedError: a game cannot start while a seat holds an AI player the
// AI package no longer offers. It names no seat: the pregame's view lists
// every such seat.
type AINotOfferedError struct{}

func (AINotOfferedError) Error() string {
	return "a seat holds an AI player that is not offered"
}

// Service runs the operations on games.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	// players goes to ai.TakeTurnWith. Its entries are all nil, so each seat
	// is played by its labels, unless New was given a player.
	players [engine.Seats]ai.Player
}

// New returns a service that keeps its games in the pool's database. A
// player that is not nil makes the move of every AI seat, whatever the seat's
// labels name; it is for tests, and production passes nil.
func New(pool *pgxpool.Pool, log *slog.Logger, player ai.Player) *Service {
	s := &Service{pool: pool, log: log}
	if player != nil {
		for seat := range s.players {
			s.players[seat] = player
		}
	}
	return s
}

// Created is a game that was just created, in its pregame.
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
	// It is for telling whether anything did: nothing sends it on.
	Events []engine.Event
	// Deleted is set when the game is gone: its host deleted it, or the
	// change emptied an unstarted game of humans.
	Deleted bool
	// AIDue says that the move now due is an AI player's, so that whoever
	// made the change can have it played without loading the game to ask.
	AIDue bool
	// Waited holds everyone the game was waiting on before the operation or
	// is waiting on after it: the people whose list of waiting games it may
	// have changed. It is empty when nothing changed.
	Waited []engine.PlayerID
	// Lobby says that the change may alter the lobby's lists: it changed
	// who is at the table, ended the game or deleted it. A bid, a choice of
	// trump or a card that does not end the game is not one, and nor is a
	// ready mark, which the lists do not show.
	Lobby bool
}

// Viewed is a game as one person may see it.
type Viewed struct {
	Name    string
	Version int64
	View    engine.View
	// Names holds the display name of everyone the view names.
	Names map[engine.PlayerID]string
	// AIDue says that the move due is an AI player's.
	AIDue bool
}

// CreateGame stores a new game in its pregame, with host seated as its host.
// The name is trimmed. An empty one names the game after its host, here and
// not in the page, so that everyone sees the same name. A host already in
// MaxLiveGames live games is refused with TooManyGamesError.
func (s *Service) CreateGame(ctx context.Context, host engine.PlayerID, name string) (Created, error) {
	name, err := trimName(name)
	if err != nil {
		return Created{}, err
	}
	// The seed decides every deal of the game. The engine generates no
	// randomness, so it is drawn here, once. rand.Read never fails.
	var seed engine.Seed
	_, _ = rand.Read(seed[:])
	pregame, err := engine.NewPregame(seed, host)
	if err != nil {
		return Created{}, fmt.Errorf("creating a game: %w", err)
	}

	var created Created
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := mayTakeSeat(ctx, tx, host); err != nil {
			return err
		}
		name, err := hostsDefault(ctx, tx, host, name)
		if err != nil {
			return err
		}
		game, err := storage.CreateGame(ctx, tx, name, pregame)
		created = Created{ID: game.ID, Version: game.Version}
		return err
	})
	if err != nil {
		return Created{}, fmt.Errorf("creating a game: %w", err)
	}
	return created, nil
}

// ChangeTable makes player's change to who is at the game's table. version
// is the version of the game the change was based on, and at the instant of
// the change.
//
// A leave from a started game is given the AI package's default player to
// play the seat, whatever the action carried. An AI that is added or changed,
// and every AI seat of a game that starts, is stamped with its personality's
// current version, whatever the action carried. An AI that is added, and the
// one that plays the seat of a leave from a started game, is given a name
// drawn from the AI package's pool, whatever the action carried.
//
// A join, or the taking of an AI's seat, by a player already in MaxLiveGames
// live games is refused with TooManyGamesError. Taking back a seat never is:
// the game has counted all along.
func (s *Service) ChangeTable(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.TableAction, at time.Time) (Change, error) {
	change, err := s.change(ctx, id, &version, at, func(tx pgx.Tx, state engine.State) (engine.State, []engine.Event, error) {
		// Checked here and not before the transaction, so that a request
		// with no version, a stale one or a missing game is refused for
		// that first, as every other is.
		switch a := action.(type) {
		case engine.Leave:
			a.StandIn = ai.Default()
			// Only a started game seats the stand-in; a pregame frees the
			// seat.
			if inPlay(state) {
				name, err := drawName(ctx, tx, state, player)
				if err != nil {
					return nil, nil, err
				}
				a.StandIn.Name = name
			}
			action = a
		case engine.AddAI:
			if err := offered(a.AI); err != nil {
				return nil, nil, err
			}
			a.AI.Version, _ = ai.Version(a.AI.Personality)
			name, err := drawName(ctx, tx, state, player)
			if err != nil {
				return nil, nil, err
			}
			a.AI.Name = name
			action = a
		case engine.ChangeAI:
			if err := offered(a.AI); err != nil {
				return nil, nil, err
			}
			a.AI.Version, _ = ai.Version(a.AI.Personality)
			action = a
		case engine.StartGame:
			if pregame, ok := state.(engine.Pregame); ok {
				return startGame(pregame, player, a)
			}
		case engine.Join, engine.TakeAISeat:
			// The engine's own refusals come first, as for a start.
			next, events, err := engine.ApplyTable(state, player, action)
			if err != nil {
				return nil, nil, err
			}
			if err := mayTakeSeat(ctx, tx, player); err != nil {
				return nil, nil, err
			}
			return next, events, nil
		case engine.TakeSeatBack, engine.SetReady, engine.RemoveAI, engine.RemovePlayer:
		}
		return engine.ApplyTable(state, player, action)
	})
	if err != nil {
		return Change{}, fmt.Errorf("changing the table of game %d: %w", id, err)
	}
	if _, ready := action.(engine.SetReady); len(change.Events) > 0 && !ready {
		change.Lobby = true
	}
	return change, nil
}

// mayTakeSeat returns TooManyGamesError if the player is in as many live
// games as a person may be. Call it before the new seat is stored, and after
// locking the game if there is one (storage.LiveGames says why).
func mayTakeSeat(ctx context.Context, tx pgx.Tx, player engine.PlayerID) error {
	live, err := storage.LiveGames(ctx, tx, player)
	if err != nil {
		return err
	}
	if live >= MaxLiveGames {
		return TooManyGamesError{}
	}
	return nil
}

// startGame starts the pregame with each AI seat stamped with its
// personality's current version. A seat whose personality is not offered
// stops the start; the engine's own refusals come first, so that a caller who
// may not start the game, or a table that is not ready, hears that instead.
func startGame(pregame engine.Pregame, player engine.PlayerID, action engine.StartGame) (engine.State, []engine.Event, error) {
	for seat, occupant := range pregame.Seats {
		if a, ok := occupant.(engine.AI); ok {
			// A personality with no version leaves zero; such a seat is
			// refused below.
			action.Versions[seat], _ = ai.Version(a.Personality)
		}
	}
	next, events, err := engine.ApplyTable(pregame, player, action)
	if err != nil {
		return nil, nil, err
	}
	for _, occupant := range pregame.Seats {
		if a, ok := occupant.(engine.AI); ok && offered(a) != nil {
			return nil, nil, AINotOfferedError{}
		}
	}
	return next, events, nil
}

// inPlay reports whether the game has started and is not over.
func inPlay(state engine.State) bool {
	switch state.Phase() {
	case engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying:
		return true
	case engine.PhasePregame, engine.PhaseFinished, engine.PhaseAbandoned:
	}
	return false
}

// drawName draws the name of an AI that is to take a seat at the table: one
// that is not the name of an AI seated, nor the display name of anyone the
// table names, which includes the people AI players stand in for.
func drawName(ctx context.Context, tx pgx.Tx, state engine.State, player engine.PlayerID) (string, error) {
	view := engine.ViewFor(state, engine.ViewerFor(state, player))
	var taken []string
	for _, occupant := range seatsOf(view) {
		if a, ok := occupant.(engine.AI); ok {
			taken = append(taken, a.Name)
		}
	}
	names, err := storage.DisplayNames(ctx, tx, people(view))
	if err != nil {
		return "", fmt.Errorf("drawing an AI player's name: %w", err)
	}
	for _, name := range names {
		taken = append(taken, name)
	}
	rng := mathrand.New(mathrand.NewPCG(mathrand.Uint64(), mathrand.Uint64()))
	return ai.DrawName(taken, rng), nil
}

func offered(seat engine.AI) error {
	if !ai.Offers(seat.Personality, seat.Difficulty) {
		return UnknownAIError{Personality: seat.Personality, Difficulty: seat.Difficulty}
	}
	return nil
}

// Move makes player's move in the card game: a bid, a choice of trump or a
// card. version is the version of the game the move was based on, and at the
// instant of the move.
func (s *Service) Move(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, action engine.Action, at time.Time) (Change, error) {
	if player <= 0 {
		return Change{}, fmt.Errorf("moving in game %d: invalid player id %d", id, player)
	}
	change, err := s.change(ctx, id, &version, at, func(_ pgx.Tx, state engine.State) (engine.State, []engine.Event, error) {
		// The engine takes a seat, and this is the only way to one.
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
// same move finds it made. at is the instant of the move.
func (s *Service) AIMove(ctx context.Context, id storage.GameID, at time.Time) (Change, error) {
	var fault error
	change, err := s.change(ctx, id, nil, at, func(_ pgx.Tx, state engine.State) (engine.State, []engine.Event, error) {
		turn, err := ai.TakeTurnWith(state, s.players)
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

// StartedWithAI returns every game being played that has an AI player in a
// seat: the games in which an AI's move may be due. It does not say in which
// one is; AIMove finds that out, one game at a time.
func (s *Service) StartedWithAI(ctx context.Context) ([]storage.GameID, error) {
	return storage.StartedGamesWithAI(ctx, s.pool)
}

// View returns the game as player may see it. Anyone may view a game; only
// a player in a seat is shown a hand, and only their own.
func (s *Service) View(ctx context.Context, id storage.GameID, player engine.PlayerID) (Viewed, error) {
	if player <= 0 {
		return Viewed{}, fmt.Errorf("viewing game %d: invalid player id %d", id, player)
	}
	var viewed Viewed
	// The game is read in several queries with no lock. Repeatable read
	// gives them all one moment of the database, so a move that commits
	// part-way through cannot show in some and not in others.
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		game, err := storage.Load(ctx, tx, id)
		if err != nil {
			return err
		}
		view := engine.ViewFor(game.State, engine.ViewerFor(game.State, player))
		names, err := storage.DisplayNames(ctx, tx, people(view))
		if err != nil {
			return err
		}
		viewed = Viewed{
			Name:    game.Name,
			Version: game.Version,
			View:    view,
			Names:   names,
			AIDue:   ai.Due(game.State),
		}
		return nil
	})
	if err != nil {
		return Viewed{}, fmt.Errorf("viewing game %d: %w", id, err)
	}
	return viewed, nil
}

// WaitingGames returns the games waiting on player, the first being the one
// to go to next.
func (s *Service) WaitingGames(ctx context.Context, player engine.PlayerID) ([]storage.GameID, error) {
	return storage.WaitingGames(ctx, s.pool, player)
}

// LobbyGames returns every game not yet started and every game in
// progress, newest first, as the lobby lists them.
func (s *Service) LobbyGames(ctx context.Context) ([]storage.ListedGame, error) {
	return storage.LobbyGames(ctx, s.pool)
}

// FinishedGames returns up to limit of the finished games the player holds a
// seat in, newest first, continuing after the game given or from the newest.
func (s *Service) FinishedGames(ctx context.Context, player engine.PlayerID, after *storage.FinishedAfter, limit int) ([]storage.FinishedGame, error) {
	return storage.FinishedGames(ctx, s.pool, player, after, limit)
}

// Version returns the version the game is at, which is all that someone
// already holding the game needs to learn that it has not changed.
func (s *Service) Version(ctx context.Context, id storage.GameID) (int64, error) {
	return storage.GameVersion(ctx, s.pool, id)
}

// people returns everyone a view names: the humans seated, and those whose
// seat an AI is playing.
func people(view engine.View) []engine.PlayerID {
	var players []engine.PlayerID
	for _, occupant := range seatsOf(view) {
		switch o := occupant.(type) {
		case engine.Human:
			players = append(players, o.Player)
		case engine.AI:
			if o.Original.Player != 0 {
				players = append(players, o.Original.Player)
			}
		}
	}
	return players
}

// seatsOf returns who is in each seat of a view. A free seat is nil.
func seatsOf(view engine.View) [engine.Seats]engine.Occupant {
	var seats [engine.Seats]engine.Occupant
	switch v := view.(type) {
	case engine.PregameView:
		seats = v.Seats
	case engine.BiddingView:
		seats = v.Seats
	case engine.TrumpSelectionView:
		seats = v.Seats
	case engine.PlayingView:
		seats = v.Seats
	case engine.FinishedView:
		seats = v.Seats
	case engine.AbandonedView:
		seats = v.Seats
	}
	return seats
}

// trimName returns the name with the whitespace at its ends removed, or
// InvalidNameError if it is then too long or holds a control character. A
// game's name has this rule wherever it is set. Postgres refuses a NUL in
// text, and the other control characters have no place in a name shown to
// others.
func trimName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n > MaxNameLength {
		return "", InvalidNameError{Length: n}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", InvalidNameError{Length: n, Control: true}
	}
	return name, nil
}

// hostsDefault returns a trimmed name, or for an empty one the name the
// game takes after its host. It is decided here and not in the page, so
// that everyone sees the same name.
func hostsDefault(ctx context.Context, tx pgx.Tx, host engine.PlayerID, name string) (string, error) {
	if name != "" {
		return name, nil
	}
	names, err := storage.DisplayNames(ctx, tx, []engine.PlayerID{host})
	if err != nil {
		return "", err
	}
	hostName, found := names[host]
	if !found {
		return "", fmt.Errorf("the host is user %d: %w", host, storage.ErrNoUser)
	}
	// A display name is short enough that this always fits.
	return hostName + "'s game", nil
}

// Rename gives a game a new name, by the rule CreateGame applies. version is
// the version of the game the decision was based on.
//
// Only the host may rename a game, and only before it starts: the name is
// shown where people find a game to join, and a started game's name stays
// as the people looking for it know it. The phase is checked before the
// caller, as for deleting. Like who may delete, this is decided here and not
// by the engine, whose state holds no name. A name already the game's
// changes nothing and keeps the version.
func (s *Service) Rename(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, name string) (Change, error) {
	var change Change
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		game, err := lockAt(ctx, tx, id, &version)
		if err != nil {
			return err
		}
		host, err := hostMayRename(game.State, player)
		if err != nil {
			return err
		}
		name, err := trimName(name)
		if err != nil {
			return err
		}
		if name, err = hostsDefault(ctx, tx, host, name); err != nil {
			return err
		}
		if name == game.Name {
			change = Change{Version: game.Version}
			return nil
		}
		renamed, err := storage.RenameGame(ctx, tx, game, name)
		change = Change{Version: renamed.Version, Lobby: true}
		return err
	})
	if err != nil {
		return Change{}, fmt.Errorf("renaming game %d: %w", id, err)
	}
	return change, nil
}

// hostMayRename returns the host if the player is the host of a game not
// yet started, or the error that refuses them.
func hostMayRename(state engine.State, player engine.PlayerID) (engine.PlayerID, error) {
	switch phase := state.Phase(); phase {
	case engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying, engine.PhaseFinished, engine.PhaseAbandoned:
		return 0, engine.NotInPregameError{Phase: phase}
	case engine.PhasePregame:
	}
	host, ok := engine.HostOf(state)
	if !ok || host != player {
		return 0, engine.NotHostError{}
	}
	return host, nil
}

// Delete removes a game and everything stored for it, at the instant at.
// version is the version of the game the decision was based on.
//
// Who may delete is decided here and not by the engine: it is a rule about
// what the site keeps, not about play. The host may delete a game until it
// is over: a finished game belongs to the history of everyone who played
// it, and an abandoned one has no host. The engine says who the host is.
// An admin may delete any game in any state. The host's rule is applied
// first, and only a deletion it refuses is an admin's, which is recorded in
// the audit log in the same transaction. An admin deleting their own game
// as its host is not recorded: the log holds what the admin role alone
// made possible.
func (s *Service) Delete(ctx context.Context, id storage.GameID, player engine.PlayerID, version int64, at time.Time) (Change, error) {
	var waited []engine.PlayerID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		game, err := lockAt(ctx, tx, id, &version)
		if err != nil {
			return err
		}
		if refused := hostMayDelete(game.State, player); refused != nil {
			admin, err := storage.UserIsAdmin(ctx, tx, player)
			if err != nil {
				return err
			}
			if !admin {
				return refused
			}
			err = storage.InsertAudit(ctx, tx, storage.AuditEntry{
				At:     at,
				Action: storage.AuditDeleteGame,
				Actor:  player,
				Game:   &storage.AuditGame{ID: id, Name: game.Name, Phase: game.State.Phase()},
			})
			if err != nil {
				return err
			}
		}
		waited = engine.WaitingOn(game.State)
		return storage.DeleteGame(ctx, tx, id)
	})
	if err != nil {
		return Change{}, fmt.Errorf("deleting game %d: %w", id, err)
	}
	return Change{Deleted: true, Waited: waited, Lobby: true}, nil
}

// hostMayDelete returns nil if the player is the host of a game that is not
// over, or the error that refuses them as a host.
func hostMayDelete(state engine.State, player engine.PlayerID) error {
	switch phase := state.Phase(); phase {
	case engine.PhaseFinished, engine.PhaseAbandoned:
		return GameOverError{Phase: phase}
	case engine.PhasePregame, engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying:
	}
	if host, ok := engine.HostOf(state); !ok || host != player {
		return ErrNotHost
	}
	return nil
}

// lockAt locks the game and checks that it is still at the version the
// caller decided on. version is nil for a change the server makes from the
// state it has just loaded.
func lockAt(ctx context.Context, tx pgx.Tx, id storage.GameID, version *int64) (storage.Game, error) {
	if version != nil && *version == 0 {
		return storage.Game{}, ErrNoVersion
	}
	game, err := storage.LoadForUpdate(ctx, tx, id)
	if err != nil {
		return storage.Game{}, err
	}
	if version != nil && *version != game.Version {
		return storage.Game{}, VersionConflictError{Sent: *version, Current: game.Version}
	}
	return game, nil
}

// change runs the steps every change to a game shares: lock the game at its
// version, ask the engine through apply, store the answer. at is the instant
// of the change: the game waits from then on whoever it newly waits on.
func (s *Service) change(ctx context.Context, id storage.GameID, version *int64, at time.Time, apply func(pgx.Tx, engine.State) (engine.State, []engine.Event, error)) (Change, error) {
	var change Change
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		game, err := lockAt(ctx, tx, id, version)
		if err != nil {
			return err
		}
		after, events, err := apply(tx, game.State)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			// Nothing happened, so nothing is stored and the version
			// stays: it moves only when the game changes.
			change = Change{Version: game.Version, AIDue: ai.Due(game.State)}
			return nil
		}
		if pregame, ok := after.(engine.Pregame); ok && pregame.Empty() {
			// The last human left before the start. The game goes in the same
			// transaction, so an empty game is never there to be found.
			change = Change{Events: events, Deleted: true, Lobby: true}
			return storage.DeleteGame(ctx, tx, id)
		}
		saved, err := storage.Save(ctx, tx, game, after, events, at)
		change = Change{
			Version: saved.Version,
			Events:  events,
			AIDue:   ai.Due(after),
			Waited:  waited(game.State, after),
			Lobby:   ended(after),
		}
		return err
	})
	if err != nil {
		return Change{}, err
	}
	return change, nil
}

// ended reports whether the game is over, which takes it out of the lobby.
func ended(state engine.State) bool {
	switch phase := state.Phase(); phase {
	case engine.PhaseFinished, engine.PhaseAbandoned:
		return true
	case engine.PhasePregame, engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying:
	}
	return false
}

// waited returns everyone a game was waiting on before a change or is
// waiting on after it, each once.
func waited(before, after engine.State) []engine.PlayerID {
	players := engine.WaitingOn(before)
	for _, player := range engine.WaitingOn(after) {
		if !slices.Contains(players, player) {
			players = append(players, player)
		}
	}
	return players
}
