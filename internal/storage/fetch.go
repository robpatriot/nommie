package storage

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/storage/db"
)

// gameRows holds every row the loader reads for one game.
type gameRows struct {
	game   db.GetGameRow
	seats  []db.ListSeatsRow
	rounds []db.ListRoundsRow
	// bids and scores are those of every round.
	bids   []db.ListBidsRow
	scores []db.ListRoundScoresRow
	// tricks and plays are those of the latest round stored.
	tricks []db.ListLatestRoundTricksRow
	plays  []db.ListLatestRoundPlaysRow
	// finalTrick holds the cards of the last trick of the latest round that
	// has scores.
	finalTrick []db.ListFinalTrickPlaysRow
}

// fetch reads the game's rows in one round trip to the database, where a
// call for each query would make eight. With lock set, the first query locks
// the game's row, and the database runs the rest only once it holds the lock.
// It returns pgx.ErrNoRows if there is no game with that id.
//
// The generated code can send one query at a time only, so the queries are
// sent here, with the text and the row types generated for them: each result
// is read by position into the struct of its own query, whose fields are that
// query's columns in order. A row with another number of columns is refused.
func fetch(ctx context.Context, tx pgx.Tx, id GameID, lock bool) (rows gameRows, err error) {
	batch := &pgx.Batch{}
	if lock {
		batch.Queue(db.LockGame, int64(id))
	} else {
		batch.Queue(db.GetGame, int64(id))
	}
	for _, query := range []string{
		db.ListSeats, db.ListRounds, db.ListBids, db.ListRoundScores,
		db.ListLatestRoundTricks, db.ListLatestRoundPlays, db.ListFinalTrickPlays,
	} {
		batch.Queue(query, int64(id))
	}
	results := tx.SendBatch(ctx, batch)
	defer func() {
		// Closing reads whatever was not read, and reports an error only
		// where none was met on the way.
		if closeErr := results.Close(); err == nil {
			err = closeErr
		}
	}()

	// The results come in the order the queries were queued.
	if lock {
		locked, err := collectOne[db.LockGameRow](results)
		if err != nil {
			return gameRows{}, err
		}
		rows.game = db.GetGameRow(locked)
	} else if rows.game, err = collectOne[db.GetGameRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.seats, err = collect[db.ListSeatsRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.rounds, err = collect[db.ListRoundsRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.bids, err = collect[db.ListBidsRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.scores, err = collect[db.ListRoundScoresRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.tricks, err = collect[db.ListLatestRoundTricksRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.plays, err = collect[db.ListLatestRoundPlaysRow](results); err != nil {
		return gameRows{}, err
	}
	if rows.finalTrick, err = collect[db.ListFinalTrickPlaysRow](results); err != nil {
		return gameRows{}, err
	}
	return rows, nil
}

// collect reads the next result of a batch.
func collect[Row any](results pgx.BatchResults) ([]Row, error) {
	rows, err := results.Query()
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Row])
}

// collectOne reads the next result of a batch, which must hold one row. It
// returns pgx.ErrNoRows if it holds none.
func collectOne[Row any](results pgx.BatchResults) (Row, error) {
	rows, err := results.Query()
	if err != nil {
		var none Row
		return none, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Row])
}
