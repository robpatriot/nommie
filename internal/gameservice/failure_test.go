//go:build integration

package gameservice_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

func TestCancelledTableChangeLeavesTheGameAsItWas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	before := e.view(id, host)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.svc.ChangeTable(ctx, id, host, before.Version, engine.AddAI{AI: ai.Default()}, time.Now()); err == nil {
		t.Fatal("a change with a cancelled context succeeded")
	}
	sameGame(t, e.view(id, host), before)

	// No lock was left held, and the change is still possible at the version.
	c, err := e.svc.ChangeTable(t.Context(), id, host, before.Version, engine.AddAI{AI: ai.Default()}, time.Now())
	if err != nil {
		t.Fatalf("the same change with a live context: %v", err)
	}
	if c.Version != before.Version+1 {
		t.Fatalf("version %d, want %d", c.Version, before.Version+1)
	}
}

func TestCancelledMoveLeavesTheGameAsItWas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	before := e.advanceToHuman(id, host)
	move := legalMove(t, before.View)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.svc.Move(ctx, id, host, before.Version, move, time.Now()); err == nil {
		t.Fatal("a move with a cancelled context succeeded")
	}
	sameGame(t, e.view(id, host), before)

	c, err := e.svc.Move(t.Context(), id, host, before.Version, move, time.Now())
	if err != nil {
		t.Fatalf("the same move with a live context: %v", err)
	}
	if c.Version != before.Version+1 {
		t.Fatalf("version %d, want %d", c.Version, before.Version+1)
	}
}

// storedRows returns every row stored for the game, table by table.
func (e *env) storedRows(id storage.GameID) map[string][]string {
	e.t.Helper()
	queries := map[string]string{
		"games":        "SELECT row_to_json(t)::text FROM games t WHERE id = $1 ORDER BY 1",
		"game_seats":   "SELECT row_to_json(t)::text FROM game_seats t WHERE game_id = $1 ORDER BY 1",
		"rounds":       "SELECT row_to_json(t)::text FROM rounds t WHERE game_id = $1 ORDER BY 1",
		"bids":         "SELECT row_to_json(t)::text FROM bids t WHERE game_id = $1 ORDER BY 1",
		"tricks":       "SELECT row_to_json(t)::text FROM tricks t WHERE game_id = $1 ORDER BY 1",
		"plays":        "SELECT row_to_json(t)::text FROM plays t WHERE game_id = $1 ORDER BY 1",
		"round_scores": "SELECT row_to_json(t)::text FROM round_scores t WHERE game_id = $1 ORDER BY 1",

		"stand_in_bids":   "SELECT row_to_json(t)::text FROM stand_in_bids t WHERE game_id = $1 ORDER BY 1",
		"stand_in_plays":  "SELECT row_to_json(t)::text FROM stand_in_plays t WHERE game_id = $1 ORDER BY 1",
		"stand_in_trumps": "SELECT row_to_json(t)::text FROM stand_in_trumps t WHERE game_id = $1 ORDER BY 1",
	}
	out := map[string][]string{}
	for table, q := range queries {
		rows, err := e.pool.Query(e.t.Context(), q, int64(id))
		if err != nil {
			e.t.Fatalf("reading %s: %v", table, err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				e.t.Fatalf("reading %s: %v", table, err)
			}
			out[table] = append(out[table], s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			e.t.Fatalf("reading %s: %v", table, err)
		}
	}
	return out
}

func TestSaveFailingPartWayStoresNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	v := e.advanceToHuman(id, host)
	if _, ok := v.View.(engine.BiddingView); !ok {
		t.Fatalf("the host's first turn is in a %T, want bidding", v.View)
	}
	move := legalMove(t, v.View)

	// The database refuses every change to a game's own row, which a save
	// writes last: the bid's row is written first and must not outlive the
	// failure. A row planted for the save to collide with would not do, since
	// the loader would read it and the service would see a different game.
	// The test's database is its own, so the trigger affects nothing else.
	owner := testdb.Owner(t, e.pool)
	for _, stmt := range []string{
		`CREATE FUNCTION refuse_change() RETURNS trigger LANGUAGE plpgsql AS
		 $$ BEGIN RAISE EXCEPTION 'changes to a game are refused'; END $$`,
		`CREATE TRIGGER refuse_change BEFORE UPDATE ON games
		 FOR EACH ROW EXECUTE FUNCTION refuse_change()`,
	} {
		if _, err := owner.Exec(t.Context(), stmt); err != nil {
			t.Fatalf("making the database refuse changes to a game: %v", err)
		}
	}
	rowsBefore := e.storedRows(id)

	_, err := e.svc.Move(t.Context(), id, host, v.Version, move, time.Now())
	if err == nil {
		t.Fatal("the move succeeded though the change could not be stored")
	}
	var rule engine.RuleError
	if errors.As(err, &rule) {
		t.Fatalf("got a rule error: %v", err)
	}
	var vc gameservice.VersionConflictError
	if errors.As(err, &vc) {
		t.Fatalf("got a version conflict: %v", err)
	}
	if got := e.storedRows(id); !reflect.DeepEqual(got, rowsBefore) {
		t.Fatalf("stored rows changed:\n%v\nwas\n%v", got, rowsBefore)
	}
}
