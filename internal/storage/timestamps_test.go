//go:build integration

package storage_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// checkTimes requires started_at and ended_at to be set exactly when wanted,
// and in order.
func checkTimes(t tb, tx pgx.Tx, id storage.GameID, started, ended bool) {
	var created time.Time
	var startedAt, endedAt *time.Time
	err := tx.QueryRow(t.Context(), "SELECT created_at, started_at, ended_at FROM games WHERE id = $1", id).
		Scan(&created, &startedAt, &endedAt)
	if err != nil {
		t.Fatalf("reading the times: %v", err)
	}
	if (startedAt != nil) != started {
		t.Fatalf("started_at set: %t, want %t", startedAt != nil, started)
	}
	if (endedAt != nil) != ended {
		t.Fatalf("ended_at set: %t, want %t", endedAt != nil, ended)
	}
	if startedAt != nil && startedAt.Before(created) {
		t.Fatalf("started_at %v is before created_at %v", startedAt, created)
	}
	if endedAt != nil && startedAt != nil && endedAt.Before(*startedAt) {
		t.Fatalf("ended_at %v is before started_at %v", endedAt, startedAt)
	}
}

func TestTimesOfAGameThatIsStartedThenAbandoned(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(20))
	checkTimes(t, tx, h.g.ID, false, false)

	u2 := newUser(t, tx)
	h.must(u2, engine.Join{})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.SetReady{Ready: true})
	h.must(u2, engine.SetReady{Ready: true})
	h.must(u2, engine.SetReady{Ready: false})
	checkTimes(t, tx, h.g.ID, false, false)

	h.must(u2, engine.SetReady{Ready: true})
	h.must(host, startGame(h.g.State))
	checkTimes(t, tx, h.g.ID, true, false)

	h.play(rand.New(rand.NewPCG(3, 3)), 12)
	checkTimes(t, tx, h.g.ID, true, false)

	h.must(host, engine.Leave{StandIn: standIn})
	checkTimes(t, tx, h.g.ID, true, false)
	h.must(u2, engine.Leave{StandIn: standIn})
	if h.g.State.Phase() != engine.PhaseAbandoned {
		t.Fatalf("phase %d, want abandoned", h.g.State.Phase())
	}
	checkTimes(t, tx, h.g.ID, true, true)
}

func TestTimesOfAPregameThatEmpties(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(21))
	h.must(host, engine.Leave{})
	// An empty game not yet started is deleted by the caller; it is not an abandoned game.
	checkTimes(t, tx, h.g.ID, false, false)
}

func TestBidsAndPlaysAreStamped(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, _ := startedGameAfter(t, tx, 22, 30)
	for _, table := range []string{"bids", "plays"} {
		if queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1", h.g.ID) == 0 {
			t.Fatalf("no %s rows", table)
		}
		if got := queryInt(t, tx, "SELECT count(*) FROM "+table+" WHERE game_id = $1 AND created_at IS NULL", h.g.ID); got != 0 {
			t.Errorf("%d %s rows have no created_at", got, table)
		}
		// Every row is stamped no earlier than its game.
		if got := queryInt(t, tx, "SELECT count(*) FROM "+table+" r JOIN games g ON g.id = r.game_id WHERE g.id = $1 AND r.created_at < g.created_at", h.g.ID); got != 0 {
			t.Errorf("%d %s rows are older than their game", got, table)
		}
	}
}
