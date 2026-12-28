//go:build integration

package gameservice_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

var moveKinds = []string{"bid", "play", "trump"}

// markedSeatQueries give, for each kind of move, the seat of every move of a
// game that is marked as a stand-in's.
var markedSeatQueries = map[string]string{
	"bid":   "SELECT seat FROM bids WHERE game_id = $1 AND stand_in",
	"play":  "SELECT seat FROM plays WHERE game_id = $1 AND stand_in",
	"trump": "SELECT trump_seat FROM rounds WHERE game_id = $1 AND trump_stand_in",
}

// markedSeats returns the seats of the committed moves of one kind that are
// marked as a stand-in's.
func (e *env) markedSeats(id storage.GameID, kind string) []int {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), markedSeatQueries[kind], int64(id))
	if err != nil {
		e.t.Fatalf("reading marked %ss: %v", kind, err)
	}
	seats, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		e.t.Fatalf("reading marked %ss: %v", kind, err)
	}
	return seats
}

// standInCounts returns how many committed moves of each kind are marked.
func (e *env) standInCounts(id storage.GameID) map[string]int {
	e.t.Helper()
	out := map[string]int{}
	for _, kind := range moveKinds {
		out[kind] = len(e.markedSeats(id, kind))
	}
	return out
}

func (e *env) standInSeats(id storage.GameID) []int {
	e.t.Helper()
	var seats []int
	for _, kind := range moveKinds {
		seats = append(seats, e.markedSeats(id, kind)...)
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
	if got := e.standInSeats(id); len(got) != 0 {
		t.Fatalf("a leave marked moves of seats %v", got)
	}

	// Moves of the host and of the AI the host added come first, and are not
	// marked. The stand-in's own move is the first to be made at the leaver's
	// seat.
	standInPhase := e.untilDue(id, host, hostSeat, leaverSeat, func() {
		if got := e.standInSeats(id); len(got) != 0 {
			t.Fatalf("moves before the stand-in's are marked, of seats %v", got)
		}
	})

	c := e.aiMove(id, host)
	if len(c.Events) == 0 {
		t.Fatal("no AI move was made for the stand-in")
	}
	var kind string
	switch standInPhase.(type) {
	case engine.BiddingView:
		kind = "bid"
	case engine.TrumpSelectionView:
		kind = "trump"
	case engine.PlayingView:
		kind = "play"
	case engine.PregameView, engine.FinishedView:
		t.Fatalf("the stand-in was due in a %T", standInPhase)
	}
	got := e.standInCounts(id)
	for _, name := range moveKinds {
		want := 0
		if name == kind {
			want = 1
		}
		if got[name] != want {
			t.Fatalf("after the stand-in's move %d %ss are marked, want %d (%v)", got[name], name, want, got)
		}
	}
	if seats := e.standInSeats(id); len(seats) != 1 || seats[0] != int(leaverSeat) {
		t.Fatalf("the mark is for seats %v, want [%d]", seats, leaverSeat)
	}

	// The human returns and moves: no new mark.
	e.table(id, leaver, engine.TakeSeatBack{})
	e.untilDue(id, host, hostSeat, leaverSeat, func() {})
	own := e.view(id, leaver)
	e.move(id, leaver, legalMove(t, own.View))
	if after := e.standInCounts(id); after[kind] != 1 || len(e.standInSeats(id)) != 1 {
		t.Fatalf("the returned human's move changed the marks: %v", after)
	}
}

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
	if _, err := attemptAIMove(t.Context(), e.svc, id, time.Now()); err == nil {
		t.Fatal("the stand-in's move succeeded though the change could not be stored")
	}
	if seats := e.standInSeats(id); len(seats) != 0 {
		t.Errorf("a failed move left marks for seats %v", seats)
	}
	if after := e.storedRows(id); !reflect.DeepEqual(after, before) {
		t.Errorf("the failed move changed the stored rows:\n%v\nwas\n%v", after, before)
	}
}
