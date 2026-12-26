// Package storage keeps games in the database. It holds the one loader, which
// turns rows into the engine's state, and the writer, which turns what the
// engine did into rows.
//
// Neither works out a rule. The writer copies what the engine stated and the
// loader copies it back; rows that do not fit together are an error, never
// something to guess from.
//
// Every function takes the transaction it works in and begins none: the
// caller decides what happens together.
package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// GameID identifies a stored game.
type GameID int64

// Game is a stored game at one version.
type Game struct {
	ID   GameID
	Name string
	// Version goes up by one with every saved change, from 1.
	Version int64
	// JoinCode opens the game to people with no seat in it. It is empty when
	// the game is not locked. It must reach no log.
	JoinCode string
	State    engine.State
}

// ErrNoGame is returned when no game has the id asked for.
var ErrNoGame = errors.New("no such game")

// CreateGame stores a new game in its pregame and returns it at version 1. An
// empty joinCode leaves the game not locked.
func CreateGame(ctx context.Context, tx pgx.Tx, name, joinCode string, pregame engine.Pregame) (Game, error) {
	q := db.New(tx)
	id, err := q.InsertGame(ctx, db.InsertGameParams{
		Name:     name,
		Seed:     pregame.Seed[:],
		HostID:   playerColumn(pregame.Host),
		Phase:    db.GamePhasePregame,
		JoinCode: pgtype.Text{String: joinCode, Valid: joinCode != ""},
	})
	if err != nil {
		return Game{}, fmt.Errorf("creating a game: %w", err)
	}
	game := Game{ID: GameID(id), Name: name, Version: 1, JoinCode: joinCode, State: pregame}
	if err := writeSeats(ctx, q, game.ID, pregame); err != nil {
		return Game{}, fmt.Errorf("creating game %d: %w", id, err)
	}
	return game, nil
}

// GameVersion returns the version the game is at. It returns ErrNoGame if
// there is no game with that id.
func GameVersion(ctx context.Context, conn Conn, id GameID) (int64, error) {
	row, err := db.New(conn).GetGame(ctx, int64(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("reading the version of game %d: %w", id, ErrNoGame)
		}
		return 0, fmt.Errorf("reading the version of game %d: %w", id, err)
	}
	return row.Version, nil
}

// StartedGamesWithAI returns the id of every game being played that has an AI
// player in a seat, oldest first.
func StartedGamesWithAI(ctx context.Context, conn Conn) ([]GameID, error) {
	rows, err := db.New(conn).ListStartedGamesWithAI(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the started games with an AI player: %w", err)
	}
	ids := make([]GameID, len(rows))
	for i, id := range rows {
		ids[i] = GameID(id)
	}
	return ids, nil
}

// WaitingGames returns the games waiting on the user: the started games in
// which their move is due. Games with another human playing come first,
// then the longest waiting, then by id.
func WaitingGames(ctx context.Context, conn Conn, user engine.PlayerID) ([]GameID, error) {
	rows, err := db.New(conn).ListWaitingGames(ctx, playerColumn(user))
	if err != nil {
		return nil, fmt.Errorf("listing the games waiting on user %d: %w", user, err)
	}
	ids := make([]GameID, len(rows))
	for i, id := range rows {
		ids[i] = GameID(id)
	}
	return ids, nil
}

// LockVersion locks the game until the transaction ends, as LoadForUpdate
// does, and returns the version it is at without reading the rest. It is for
// a change worked out beforehand, from a game read at a version it knows. It
// returns ErrNoGame if there is no game with that id.
func LockVersion(ctx context.Context, tx pgx.Tx, id GameID) (int64, error) {
	row, err := db.New(tx).LockGame(ctx, int64(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("locking game %d: %w", id, ErrNoGame)
		}
		return 0, fmt.Errorf("locking game %d: %w", id, err)
	}
	return row.Version, nil
}

// RenameGame stores the game's new name and moves its version on by one,
// changing nothing else. The caller holds the game's row locked at
// game.Version, so a row the update misses is a fault, not a conflict.
func RenameGame(ctx context.Context, tx pgx.Tx, game Game, name string) (Game, error) {
	version, err := db.New(tx).RenameGame(ctx, db.RenameGameParams{
		ID:      int64(game.ID),
		Version: game.Version,
		Name:    name,
	})
	if err != nil {
		return Game{}, fmt.Errorf("renaming game %d at version %d: %w", game.ID, game.Version, err)
	}
	game.Name = name
	game.Version = version
	return game, nil
}

// DeleteGame removes a game and everything stored for it.
func DeleteGame(ctx context.Context, tx pgx.Tx, id GameID) error {
	n, err := db.New(tx).DeleteGame(ctx, int64(id))
	if err != nil {
		return fmt.Errorf("deleting game %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("deleting game %d: %w", id, ErrNoGame)
	}
	return nil
}
