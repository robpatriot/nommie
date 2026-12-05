// Package storage keeps games in the database. It holds the one loader, which
// turns rows into the engine's state, and the writer, which turns what the
// engine did into rows (D-15).
//
// Neither works out a rule. The writer copies what the engine stated and the
// loader copies it back; rows that do not fit together are an error, never
// something to guess from.
//
// Every function takes the transaction it works in and begins none: the
// caller decides what happens together (D-16).
package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// GameID identifies a stored game.
type GameID int64

// Game is a stored game at one version.
type Game struct {
	ID   GameID
	Name string
	// Version goes up by one with every saved change, from 1 (D-17).
	Version int64
	State   engine.State
}

// ErrNoGame is returned when no game has the id asked for.
var ErrNoGame = errors.New("no such game")

// CreateUser adds a user and returns their id.
func CreateUser(ctx context.Context, tx pgx.Tx) (engine.PlayerID, error) {
	id, err := db.New(tx).CreateUser(ctx)
	if err != nil {
		return 0, fmt.Errorf("creating a user: %w", err)
	}
	return engine.PlayerID(id), nil
}

// CreateGame stores a new game in its lobby and returns it at version 1.
func CreateGame(ctx context.Context, tx pgx.Tx, name string, lobby engine.Lobby) (Game, error) {
	q := db.New(tx)
	id, err := q.InsertGame(ctx, db.InsertGameParams{
		Name:   name,
		Seed:   lobby.Seed[:],
		HostID: playerColumn(lobby.Host),
		Phase:  db.GamePhaseLobby,
		Joins:  int32(lobby.Joins),
	})
	if err != nil {
		return Game{}, fmt.Errorf("creating a game: %w", err)
	}
	game := Game{ID: GameID(id), Name: name, Version: 1, State: lobby}
	if err := writeSeats(ctx, q, game.ID, lobby); err != nil {
		return Game{}, fmt.Errorf("creating game %d: %w", id, err)
	}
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
