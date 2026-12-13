//go:build integration

package storage_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/testdb"
)

const foreignKeyViolation = "23503"

// Criterion 9, for bids and for trumps.
func TestStandInBidAndTrumpConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Two bids made: two seats have not bid, and round 2 is not stored.
	h, _ := startedGameAfter(t, tx, 140, 2)
	id := h.g.ID
	bidders := collect[bidRow](t, tx, "SELECT round, position, seat, tricks FROM bids WHERE game_id = $1 ORDER BY position", id)
	if len(bidders) != 2 {
		t.Fatalf("setup: %d bids", len(bidders))
	}
	var free int
	for s := range engine.Seats {
		if s != bidders[0].Seat && s != bidders[1].Seat {
			free = s
		}
	}
	const insertBid = `INSERT INTO stand_in_bids (game_id, round, seat) VALUES ($1, $2, $3)`
	const insertTrump = `INSERT INTO stand_in_trumps (game_id, round, seat) VALUES ($1, $2, $3)`

	requireRefused(t, tx, "a stand-in bid for a seat that has not bid", foreignKeyViolation, "", insertBid, id, 1, free)
	requireRefused(t, tx, "a stand-in bid in a round with no bids", foreignKeyViolation, "", insertBid, id, 2, bidders[0].Seat)
	requireRefused(t, tx, "a stand-in bid for no game", foreignKeyViolation, "", insertBid, int64(1)<<50, 1, bidders[0].Seat)
	requireRefused(t, tx, "a stand-in trump in a round that is not stored", foreignKeyViolation, "", insertTrump, id, 2, 0)
	requireRefused(t, tx, "a stand-in trump of seat 4", checkViolation, "", insertTrump, id, 1, 4)
	requireRefused(t, tx, "a stand-in trump of seat -1", checkViolation, "", insertTrump, id, 1, -1)
	if err := refused(t, tx, insertBid, id, 1, bidders[0].Seat); err != nil {
		t.Fatalf("a stand-in bid for a bid that was made is refused: %v", err)
	}
	if err := refused(t, tx, insertTrump, id, 1, 3); err != nil {
		t.Fatalf("a stand-in trump for a stored round is refused: %v", err)
	}

	for _, s := range []int{bidders[0].Seat, bidders[1].Seat} {
		mustExec(t, tx, insertBid, id, 1, s)
		requireRefused(t, tx, "a second stand-in row for one bid", uniqueViolation, "", insertBid, id, 1, s)
	}
	mustExec(t, tx, insertTrump, id, 1, 2)
	requireRefused(t, tx, "a second stand-in trump in a round", uniqueViolation, "", insertTrump, id, 1, 2)
	requireRefused(t, tx, "a second stand-in trump by another seat", uniqueViolation, "", insertTrump, id, 1, 1)

	// A row goes with the move or round it marks.
	mustExec(t, tx, `DELETE FROM bids WHERE game_id = $1 AND round = 1 AND seat = $2`, id, bidders[0].Seat)
	if n := queryInt(t, tx, `SELECT count(*) FROM stand_in_bids WHERE game_id = $1 AND seat = $2`, id, bidders[0].Seat); n != 0 {
		t.Errorf("deleting a bid left %d stand-in rows for it", n)
	}
	if n := queryInt(t, tx, `SELECT count(*) FROM stand_in_bids WHERE game_id = $1`, id); n != 1 {
		t.Errorf("deleting one bid left %d stand-in bids, want 1", n)
	}
	mustExec(t, tx, `DELETE FROM rounds WHERE game_id = $1 AND number = 1`, id)
	if n := queryInt(t, tx, `SELECT count(*) FROM stand_in_trumps WHERE game_id = $1`, id); n != 0 {
		t.Errorf("deleting a round left %d stand-in trumps", n)
	}
}

// Criterion 9, for plays.
func TestStandInPlayConstraints(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Round 1: trick 1 complete, trick 2 open with two cards played.
	h, _ := startedGameAfter(t, tx, 141, 11)
	id := h.g.ID
	all := collect[playRow](t, tx, "SELECT round, trick, position, seat, card FROM plays WHERE game_id = $1 ORDER BY trick, position", id)
	if len(all) != 6 {
		t.Fatalf("setup: %d plays", len(all))
	}
	open := all[4:]
	played := map[int]bool{open[0].Seat: true, open[1].Seat: true}
	var free int
	for s := range engine.Seats {
		if !played[s] {
			free = s
		}
	}
	const insert = `INSERT INTO stand_in_plays (game_id, round, trick, seat) VALUES ($1, $2, $3, $4)`

	requireRefused(t, tx, "a stand-in play by a seat that has not played in the trick", foreignKeyViolation, "", insert, id, 1, 2, free)
	requireRefused(t, tx, "a stand-in play in a trick that is not stored", foreignKeyViolation, "", insert, id, 1, 5, open[0].Seat)
	requireRefused(t, tx, "a stand-in play in a round that is not stored", foreignKeyViolation, "", insert, id, 2, 1, open[0].Seat)
	if err := refused(t, tx, insert, id, 1, 2, open[0].Seat); err != nil {
		t.Fatalf("a stand-in play for a card that was played is refused: %v", err)
	}
	mustExec(t, tx, insert, id, 1, 2, open[0].Seat)
	requireRefused(t, tx, "a second stand-in row for one play", uniqueViolation, "", insert, id, 1, 2, open[0].Seat)

	mustExec(t, tx, `DELETE FROM plays WHERE game_id = $1 AND round = 1 AND trick = 2 AND seat = $2`, id, open[0].Seat)
	if n := queryInt(t, tx, `SELECT count(*) FROM stand_in_plays WHERE game_id = $1`, id); n != 0 {
		t.Errorf("deleting a play left %d stand-in rows for it", n)
	}
}

func mustExec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
