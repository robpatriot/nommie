//go:build integration

package storagetest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// Copy says how a copy of the fixture game differs from it.
type Copy struct {
	Name string
	// Host is zero when nobody holds the host's powers.
	Host engine.PlayerID
	// Seats holds an engine.Human or an engine.AI in each seat. An AI whose
	// Original names a player is that human's seat, played for them since
	// they left.
	Seats   [engine.Seats]engine.Occupant
	Created time.Time
	// Started also stamps every copied round, bid and play, and begins the
	// wait on whoever a copy at a round is waiting on.
	Started time.Time
	// Ended is not used for a copy at a round.
	Ended time.Time
	// Round is zero for the finished game, or N for the game as round N's
	// bidding begins, with no bid yet made.
	Round int
}

// Beginner is what both *pgxpool.Pool and pgx.Tx provide. On a pgx.Tx, Begin
// makes a savepoint, so the copy is part of the test's transaction.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// CopyFinished stores a copy of the fixture game under a new id: finished, or
// at the start of a round. The copy marks no move as a stand-in's, even for a
// seat a human left. It fails the test if the copy does not load, or
// does not load in the phase asked for, and returns the game as loaded.
func CopyFinished(t testing.TB, db Beginner, c Copy) storage.Game {
	t.Helper()
	if c.Round != 0 && (c.Round < 2 || c.Round > engine.Rounds) {
		t.Fatalf("storagetest: a copy at round %d; want 0 for the finished game, or 2 to %d", c.Round, engine.Rounds)
	}
	ctx := t.Context()
	var game storage.Game
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		id, err := copyRows(ctx, tx, c)
		if err != nil {
			return err
		}
		if game, err = storage.Load(ctx, tx, id); err != nil {
			return err
		}
		if err := requirePhase(game.State, c.Round); err != nil {
			return fmt.Errorf("game %d: %w", id, err)
		}
		// As a save would: the seats the game now waits on are marked as
		// waiting since the change that brought the game here.
		var waiting []int64
		for _, p := range engine.WaitingOn(game.State) {
			waiting = append(waiting, int64(p))
		}
		const mark = `UPDATE game_seats SET waiting_since = $3
			WHERE game_id = $1 AND kind = 'human' AND user_id = ANY($2)`
		_, err = tx.Exec(ctx, mark, int64(id), waiting, c.Started)
		return err
	})
	if err != nil {
		t.Fatalf("storagetest: copying the fixture: %v", err)
	}
	return game
}

func copyRows(ctx context.Context, tx pgx.Tx, c Copy) (storage.GameID, error) {
	finished := c.Round == 0
	// A finished copy takes every round; a copy at round N takes rounds 1 to
	// N-1 whole, and round N's row alone.
	last, open := engine.Rounds, 0
	if !finished {
		last, open = c.Round, c.Round
	}

	var version int64
	versionOf := "SELECT version FROM fixture.games"
	args := []any{}
	if !finished {
		versionOf = "SELECT version FROM fixture.round_versions WHERE number = $1"
		args = append(args, c.Round)
	}
	if err := tx.QueryRow(ctx, versionOf, args...).Scan(&version); err != nil {
		return 0, fmt.Errorf("reading the fixture's version: %w", err)
	}

	phase := "finished"
	ended := pgtype.Timestamptz{Time: c.Ended, Valid: true}
	if !finished {
		phase, ended = "bidding", pgtype.Timestamptz{}
	}
	host := pgtype.Int8{Int64: int64(c.Host), Valid: c.Host != 0}
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO games (name, seed, host_id, phase, version, created_at, started_at, ended_at)
		SELECT $1, seed, $2, $3::game_phase, $4, $5, $6, $7 FROM fixture.games
		RETURNING id`,
		c.Name, host, phase, version, c.Created, c.Started, ended).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("copying the fixture's game: %w", err)
	}

	for seat, occupant := range c.Seats {
		if err := insertSeat(ctx, tx, id, seat, occupant); err != nil {
			return 0, err
		}
	}

	// Each takes the new id, the last round, the round left open (zero for
	// none), and, where it has one, the time of every row.
	stamped := []any{id, last, open, c.Started}
	unstamped := stamped[:3]
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO rounds (game_id, number, dealer, trump, trump_seat, trump_stand_in, created_at)
		  SELECT $1, number, dealer,
		    CASE WHEN number = $3 THEN NULL ELSE trump END,
		    CASE WHEN number = $3 THEN NULL ELSE trump_seat END,
		    CASE WHEN number = $3 THEN NULL ELSE trump_stand_in END, $4
		  FROM fixture.rounds WHERE number <= $2`, stamped},
		{`INSERT INTO bids (game_id, round, position, seat, tricks, stand_in, created_at)
		  SELECT $1, round, position, seat, tricks, stand_in, $4
		  FROM fixture.bids WHERE round <= $2 AND round <> $3`, stamped},
		{`INSERT INTO tricks (game_id, round, number, leader, winner)
		  SELECT $1, round, number, leader, winner
		  FROM fixture.tricks WHERE round <= $2 AND round <> $3`, unstamped},
		{`INSERT INTO plays (game_id, round, trick, position, seat, card, stand_in, created_at)
		  SELECT $1, round, trick, position, seat, card, stand_in, $4
		  FROM fixture.plays WHERE round <= $2 AND round <> $3`, stamped},
		{`INSERT INTO round_scores (game_id, round, seat, tricks_won, score)
		  SELECT $1, round, seat, tricks_won, score
		  FROM fixture.round_scores WHERE round <= $2 AND round <> $3`, unstamped},
	}
	for _, s := range statements {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			return 0, fmt.Errorf("copying the fixture's rows of play: %w", err)
		}
	}
	if finished {
		const results = `INSERT INTO game_results (game_id, seat, score, won)
			SELECT $1, seat, score, won FROM fixture.game_results`
		if _, err := tx.Exec(ctx, results, id); err != nil {
			return 0, fmt.Errorf("copying the fixture's results: %w", err)
		}
	}
	return storage.GameID(id), nil
}

func insertSeat(ctx context.Context, tx pgx.Tx, id int64, seat int, occupant engine.Occupant) error {
	var (
		kind               string
		human              engine.Human
		personality, level pgtype.Text
		name               pgtype.Text
		major, minor       pgtype.Int2
	)
	switch o := occupant.(type) {
	case nil:
		return nil
	case engine.Human:
		kind, human = "human", o
	case engine.AI:
		kind, human = "ai", o.Original
		personality = pgtype.Text{String: o.Personality, Valid: true}
		level = pgtype.Text{String: o.Difficulty, Valid: true}
		major = pgtype.Int2{Int16: int16(o.Version.Major), Valid: true}
		minor = pgtype.Int2{Int16: int16(o.Version.Minor), Valid: true}
		name = pgtype.Text{String: o.Name, Valid: true}
	default:
		return fmt.Errorf("seat %d: %T is not an occupant a copy can take", seat, occupant)
	}
	user := pgtype.Int8{Int64: int64(human.Player), Valid: human.Player != 0}
	joined := pgtype.Int4{Int32: int32(human.Joined), Valid: human.Player != 0}
	_, err := tx.Exec(ctx, `
		INSERT INTO game_seats (game_id, seat, kind, user_id, joined,
			ai_personality, ai_difficulty, ai_version_major, ai_version_minor, ai_name)
		VALUES ($1, $2, $3::occupant_kind, $4, $5, $6, $7, $8, $9, $10)`,
		id, seat, kind, user, joined, personality, level, major, minor, name)
	if err != nil {
		return fmt.Errorf("copying the fixture: seat %d: %w", seat, err)
	}
	return nil
}

// requirePhase fails unless state is the finished game, for round zero, or
// the start of round's bidding.
func requirePhase(state engine.State, round int) error {
	if round == 0 {
		if _, ok := state.(engine.Finished); !ok {
			return fmt.Errorf("the copy loads as a %T, want finished", state)
		}
		return nil
	}
	b, ok := state.(engine.Bidding)
	if !ok || b.Number != round || len(b.Bids) != 0 {
		return fmt.Errorf("the copy loads as %+v, want the start of round %d's bidding", state, round)
	}
	return nil
}
