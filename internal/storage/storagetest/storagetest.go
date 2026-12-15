//go:build integration

// Package storagetest brings a stored game to a late point of play cheaply,
// for tests that need such a game but not the play that leads to it: by
// moving a game on, or by copying the fixture game that every run's template
// database holds.
package storagetest

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// Advance makes moves in a started game until done holds of its state. Each
// move is the first the engine offers the seat to act, human or AI, and is
// saved as a change of its own at the instant at, so the game is one that
// play could reach, and its rows are those such play would leave. The moves
// are made in one transaction, with no service, no AI choosing and no reading
// of the game between them.
//
// It fails the test if no move is due before done holds, and if the game as
// loaded afterwards is not the one the moves made.
func Advance(t testing.TB, db *pgxpool.Pool, id storage.GameID, at time.Time, done func(engine.State) bool) {
	t.Helper()
	ctx := t.Context()
	var game storage.Game
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		g, err := storage.LoadForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		game, err = playFirstLegal(ctx, tx, g, at, done, nil)
		return err
	})
	if err != nil {
		t.Fatalf("storagetest: advancing game %d: %v", id, err)
	}
	read := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, db, read, func(tx pgx.Tx) error {
		return requireLoadsAs(ctx, tx, game)
	})
	if err != nil {
		t.Fatalf("storagetest: %v", err)
	}
}

// playFirstLegal makes the engine's first legal move for the seat to act,
// saving each as a change of its own at the instant at, until done holds of
// the state. seen, if given, is called with the game as it starts and after
// every save. It fails if no move is due before done holds.
func playFirstLegal(ctx context.Context, tx pgx.Tx, g storage.Game, at time.Time, done func(engine.State) bool, seen func(storage.Game)) (storage.Game, error) {
	if seen != nil {
		seen(g)
	}
	for !done(g.State) {
		seat, ok := engine.ToAct(g.State)
		if !ok {
			return storage.Game{}, fmt.Errorf("no move is due in a %T, and done does not hold", g.State)
		}
		legal := engine.LegalActions(g.State)
		if len(legal) == 0 {
			return storage.Game{}, fmt.Errorf("seat %d is to act in a %T and has no legal action", seat, g.State)
		}
		after, events, err := engine.Apply(g.State, seat, legal[0])
		if err != nil {
			return storage.Game{}, fmt.Errorf("seat %d: %+v refused: %w", seat, legal[0], err)
		}
		if g, err = storage.Save(ctx, tx, g, after, events, at); err != nil {
			return storage.Game{}, err
		}
		if seen != nil {
			seen(g)
		}
	}
	return g, nil
}

// requireLoadsAs fails unless the game loads as want.
func requireLoadsAs(ctx context.Context, tx pgx.Tx, want storage.Game) error {
	loaded, err := storage.Load(ctx, tx, want.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(loaded, want) {
		return fmt.Errorf("game %d loads as\n%+v\nwant the game the moves made\n%+v", want.ID, loaded, want)
	}
	return nil
}

// RoundBegun holds from the start of round n's bidding: the moment the next
// move is the first bid of round n, and any moment after it.
func RoundBegun(n int) func(engine.State) bool {
	return func(s engine.State) bool {
		switch s := s.(type) {
		case engine.Bidding:
			return s.Number >= n
		case engine.TrumpSelection:
			return s.Number >= n
		case engine.Playing:
			return s.Number >= n
		case engine.Finished:
			return true
		case engine.Pregame, engine.Abandoned:
		}
		return false
	}
}

// Finished holds once the game is over by its last round.
func Finished(s engine.State) bool {
	_, ok := s.(engine.Finished)
	return ok
}
