//go:build integration

// Package storagetest brings a stored game to a late point of play cheaply,
// for tests that need such a game but not the play that leads to it.
package storagetest

import (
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
		for !done(g.State) {
			seat, ok := engine.ToAct(g.State)
			if !ok {
				t.Fatalf("storagetest: no move is due in a %T, and done does not hold", g.State)
			}
			legal := engine.LegalActions(g.State)
			if len(legal) == 0 {
				t.Fatalf("storagetest: seat %d is to act in a %T and has no legal action", seat, g.State)
			}
			after, events, err := engine.Apply(g.State, seat, legal[0])
			if err != nil {
				t.Fatalf("storagetest: seat %d: %+v refused: %v", seat, legal[0], err)
			}
			if g, err = storage.Save(ctx, tx, g, after, events, at); err != nil {
				return err
			}
		}
		game = g
		return nil
	})
	if err != nil {
		t.Fatalf("storagetest: advancing game %d: %v", id, err)
	}
	read := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, db, read, func(tx pgx.Tx) error {
		loaded, err := storage.Load(ctx, tx, id)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(loaded, game) {
			t.Fatalf("storagetest: game %d loads as\n%+v\nwant the game the moves made\n%+v", id, loaded, game)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("storagetest: loading game %d: %v", id, err)
	}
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
