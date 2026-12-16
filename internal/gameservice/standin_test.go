//go:build integration

package gameservice_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

var standInTables = []string{"stand_in_bids", "stand_in_plays", "stand_in_trumps"}

// standInCounts returns the committed stand-in rows of a game, for each table.
func (e *env) standInCounts(id storage.GameID) map[string]int {
	e.t.Helper()
	out := map[string]int{}
	for _, table := range standInTables {
		var n int
		if err := e.pool.QueryRow(e.t.Context(), "SELECT count(*) FROM "+table+" WHERE game_id = $1", int64(id)).Scan(&n); err != nil {
			e.t.Fatalf("counting %s: %v", table, err)
		}
		out[table] = n
	}
	return out
}

func (e *env) standInSeats(id storage.GameID) []int {
	e.t.Helper()
	var seats []int
	for _, table := range standInTables {
		rows, err := e.pool.Query(e.t.Context(), "SELECT seat FROM "+table+" WHERE game_id = $1", int64(id))
		if err != nil {
			e.t.Fatalf("reading %s: %v", table, err)
		}
		for rows.Next() {
			var s int
			if err := rows.Scan(&s); err != nil {
				e.t.Fatalf("reading %s: %v", table, err)
			}
			seats = append(seats, s)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			e.t.Fatalf("reading %s: %v", table, err)
		}
	}
	return seats
}

// untilDue has the host and the AIs the host added move until the seat given
// is due, calling each after every move. It fails if that takes more than
// twenty moves.
func (e *env) untilDue(id storage.GameID, host engine.PlayerID, hostSeat, due engine.Seat, each func()) engine.View {
	e.t.Helper()
	for range 20 {
		v := e.view(id, host)
		seat, _ := toAct(v.View)
		if seat == due {
			return v.View
		}
		if seat == hostSeat {
			e.move(id, host, legalMove(e.t, v.View))
		} else {
			e.aiMove(id, host)
		}
		each()
	}
	v := e.view(id, host)
	if seat, _ := toAct(v.View); seat != due {
		e.t.Fatalf("seat %d was not due within 20 moves", due)
	}
	return v.View
}

// Criterion 11.
func TestAStandInsMoveThroughTheServiceIsRecordedAndAReturnedHumansIsNot(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	host, leaver := users[0], users[1]
	leaverSeat, ok := viewerOf(e.view(id, leaver).View).Seat()
	if !ok {
		t.Fatal("the leaver has no seat")
	}
	hostSeat, _ := viewerOf(e.view(id, host).View).Seat()

	e.table(id, leaver, engine.Leave{})
	if got := e.standInCounts(id); got["stand_in_bids"]+got["stand_in_plays"]+got["stand_in_trumps"] != 0 {
		t.Fatalf("a leave stored stand-in rows: %v", got)
	}

	// Moves of the host and of the AI the host added come first, and add no row.
	// The stand-in's own move is the first to be made at the leaver's seat.
	standInPhase := e.untilDue(id, host, hostSeat, leaverSeat, func() {
		if got := e.standInCounts(id); got["stand_in_bids"]+got["stand_in_plays"]+got["stand_in_trumps"] != 0 {
			t.Fatalf("a move before the stand-in's stored rows: %v", got)
		}
	})

	c := e.aiMove(id, host)
	if len(c.Events) == 0 {
		t.Fatal("AIMove made no move for the stand-in")
	}
	var table string
	switch standInPhase.(type) {
	case engine.BiddingView:
		table = "stand_in_bids"
	case engine.TrumpSelectionView:
		table = "stand_in_trumps"
	case engine.PlayingView:
		table = "stand_in_plays"
	case engine.PregameView, engine.FinishedView, engine.AbandonedView:
		t.Fatalf("the stand-in was due in a %T", standInPhase)
	}
	got := e.standInCounts(id)
	for _, name := range standInTables {
		want := 0
		if name == table {
			want = 1
		}
		if got[name] != want {
			t.Fatalf("after the stand-in's move %s has %d rows, want %d (%v)", name, got[name], want, got)
		}
	}
	if seats := e.standInSeats(id); len(seats) != 1 || seats[0] != int(leaverSeat) {
		t.Fatalf("the stand-in row is for seats %v, want [%d]", seats, leaverSeat)
	}

	// The human returns and moves: no new row.
	e.table(id, leaver, engine.TakeSeatBack{})
	e.untilDue(id, host, hostSeat, leaverSeat, func() {})
	own := e.view(id, leaver)
	e.move(id, leaver, legalMove(t, own.View))
	if after := e.standInCounts(id); after[table] != 1 || len(e.standInSeats(id)) != 1 {
		t.Fatalf("the returned human's move changed the stand-in rows: %v", after)
	}
}

// Criterion 12: a stand-in's move that cannot be stored leaves no row behind.
func TestAFailedStandInMoveStoresNoRow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)
	host, leaver := users[0], users[1]
	leaverSeat, _ := viewerOf(e.view(id, leaver).View).Seat()
	hostSeat, _ := viewerOf(e.view(id, host).View).Seat()
	e.table(id, leaver, engine.Leave{})
	e.untilDue(id, host, hostSeat, leaverSeat, func() {})

	// As in the test of a save failing part way: the games row is written last.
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
	before := e.storedRows(id)
	if _, err := e.svc.AIMove(t.Context(), id, time.Now()); err == nil {
		t.Fatal("the stand-in's move succeeded though the change could not be stored")
	}
	for table, n := range e.standInCounts(id) {
		if n != 0 {
			t.Errorf("a failed move left %d rows in %s", n, table)
		}
	}
	if after := e.storedRows(id); !reflect.DeepEqual(after, before) {
		t.Errorf("the failed move changed the stored rows:\n%v\nwas\n%v", after, before)
	}
}
