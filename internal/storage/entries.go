package storage

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// AddEntry records that the player may open the locked game without a seat in
// it. Doing so again changes nothing. The caller holds the game's row locked,
// or has just created it, so that no entry is given on a code that a removal
// is replacing.
func AddEntry(ctx context.Context, tx pgx.Tx, id GameID, player engine.PlayerID) error {
	err := db.New(tx).InsertEntry(ctx, db.InsertEntryParams{GameID: int64(id), UserID: int64(player)})
	if err != nil {
		return fmt.Errorf("letting user %d into game %d: %w", player, id, err)
	}
	return nil
}

// HasEntry reports whether the player has an entry for the game.
func HasEntry(ctx context.Context, tx pgx.Tx, id GameID, player engine.PlayerID) (bool, error) {
	has, err := db.New(tx).HasEntry(ctx, db.HasEntryParams{GameID: int64(id), UserID: int64(player)})
	if err != nil {
		return false, fmt.Errorf("reading whether user %d may open game %d: %w", player, id, err)
	}
	return has, nil
}

// ShutOut gives the locked game a new code and forgets the player's entry, so
// that they need the new code to open it. The caller holds the game's row
// locked.
func ShutOut(ctx context.Context, tx pgx.Tx, id GameID, player engine.PlayerID, joinCode string) error {
	q := db.New(tx)
	err := q.SetJoinCode(ctx, db.SetJoinCodeParams{
		ID:       int64(id),
		JoinCode: pgtype.Text{String: joinCode, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("changing the code of game %d: %w", id, err)
	}
	if err := q.DeleteEntry(ctx, db.DeleteEntryParams{GameID: int64(id), UserID: int64(player)}); err != nil {
		return fmt.Errorf("shutting user %d out of game %d: %w", player, id, err)
	}
	return nil
}
