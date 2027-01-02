//go:build integration

package storage_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

// markedUsers returns the users whose seat row in the game says the game is
// waiting on them, in ascending order.
func markedUsers(t tb, tx pgx.Tx, id storage.GameID) []engine.PlayerID {
	rows, err := tx.Query(t.Context(),
		"SELECT user_id FROM game_seats WHERE game_id = $1 AND waiting_since IS NOT NULL ORDER BY user_id", id)
	if err != nil {
		t.Fatalf("reading the marked seats: %v", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("reading the marked seats: %v", err)
	}
	out := make([]engine.PlayerID, len(ids))
	for i, id := range ids {
		out[i] = engine.PlayerID(id)
	}
	return out
}

func sortedPlayers(in []engine.PlayerID) []engine.PlayerID {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// waitTimes returns, for every user whose seat is marked, since when.
func waitTimes(t tb, tx pgx.Tx, id storage.GameID) map[engine.PlayerID]time.Time {
	rows, err := tx.Query(t.Context(),
		"SELECT user_id, waiting_since FROM game_seats WHERE game_id = $1 AND waiting_since IS NOT NULL", id)
	if err != nil {
		t.Fatalf("reading the wait times: %v", err)
	}
	type row struct {
		User  int64
		Since time.Time
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		t.Fatalf("reading the wait times: %v", err)
	}
	out := map[engine.PlayerID]time.Time{}
	for _, r := range list {
		out[engine.PlayerID(r.User)] = r.Since
	}
	return out
}

// checkMarker requires the seats marked in the database to be exactly the
// people the engine says the game waits on, no AI seat to be marked, no seat of
// an unstarted game to be marked, and the game to be in the list of each given
// user exactly when they are waited on.
func checkMarker(t tb, tx pgx.Tx, h *table, users []engine.PlayerID) {
	want := sortedPlayers(engine.WaitingOn(h.g.State))
	got := markedUsers(t, tx, h.g.ID)
	if !slices.Equal(got, want) {
		t.Fatalf("in %T the marked seats are %v, the engine waits on %v", h.g.State, got, want)
	}
	if _, pregame := h.g.State.(engine.Pregame); pregame && len(got) != 0 {
		t.Fatalf("an unstarted game has the seats of %v marked", got)
	}
	if n := queryInt(t, tx, "SELECT count(*) FROM game_seats WHERE game_id = $1 AND kind = 'ai' AND waiting_since IS NOT NULL", h.g.ID); n != 0 {
		t.Fatalf("%d AI seats are marked", n)
	}
	for _, u := range users {
		list, err := storage.WaitingGames(t.Context(), tx, u)
		if err != nil {
			t.Fatalf("listing the games waiting on %d: %v", u, err)
		}
		if listed := slices.Contains(list, h.g.ID); listed != slices.Contains(want, u) {
			t.Fatalf("in %T user %d listed: %t, waited on: %t", h.g.State, u, listed, slices.Contains(want, u))
		}
	}
}

// clock hands out strictly increasing instants a minute apart, with no part
// finer than a second, so that Postgres returns them unchanged.
type clock struct{ now time.Time }

func newClock() *clock { return &clock{now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)} }

func (c *clock) tick() time.Time {
	c.now = c.now.Add(time.Minute)
	return c.now
}

// newPregameHostedBy creates an unstarted game hosted by host.
func newPregameHostedBy(t tb, tx pgx.Tx, seed engine.Seed, host engine.PlayerID) *table {
	pregame, err := engine.NewPregame(seed, host)
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	created, err := storage.CreateGame(t.Context(), tx, "test game", "", pregame)
	if err != nil {
		t.Fatalf("creating a game: %v", err)
	}
	return &table{t: t, tx: tx, g: created}
}

// saveAt saves a change made at the given instant.
func (h *table) saveAt(at time.Time, after engine.State, events []engine.Event) {
	saved, err := storage.Save(h.t.Context(), h.tx, h.g, after, events, at)
	if err != nil {
		h.t.Fatalf("saving %+v: %v", events, err)
	}
	h.g = saved
	h.saves++
}

func (h *table) mustAt(at time.Time, player engine.PlayerID, action engine.TableAction) {
	after, events, err := engine.ApplyTable(h.g.State, player, action)
	if err != nil {
		h.t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	h.saveAt(at, after, events)
}

func (h *table) moveAt(at time.Time, seat engine.Seat, action engine.Action) {
	after, events, err := engine.Apply(h.g.State, seat, action)
	if err != nil {
		h.t.Fatalf("seat %d: %+v refused: %v", seat, action, err)
	}
	h.saveAt(at, after, events)
}

// playAt makes up to n card-game moves, all at the given instant. A negative n
// plays to the end.
func (h *table) playAt(at time.Time, rng *rand.Rand, n int) {
	for ; n != 0; n-- {
		seat, ok := engine.ToAct(h.g.State)
		if !ok {
			return
		}
		legal := engine.LegalActions(h.g.State)
		if len(legal) == 0 {
			h.t.Fatalf("seat %d is to act and has no legal action", seat)
		}
		h.moveAt(at, seat, legal[rng.IntN(len(legal))])
	}
}

// run is a game driven one saved change at a time, each at its own instant
// from a clock. After every change it requires the marks to match the engine
// and the recorded times to match the rule: a wait that continues across a
// change (the human was waited on before it and is after it) keeps the instant
// it had, and one that begins has the instant of the change.
type run struct {
	t     tb
	tx    pgx.Tx
	h     *table
	users []engine.PlayerID
	clk   *clock
	model map[engine.PlayerID]time.Time
	kept  int // waits that continued across a change
}

// newRun creates an unstarted game hosted by a new user, with the given number
// of users in all (the first is the host, the others have not joined).
func newRun(t tb, tx pgx.Tx, seed engine.Seed, humans int) *run {
	host := newUser(t, tx)
	r := &run{
		t:     t,
		tx:    tx,
		h:     newPregameHostedBy(t, tx, seed, host),
		users: []engine.PlayerID{host},
		clk:   newClock(),
		model: map[engine.PlayerID]time.Time{},
	}
	for len(r.users) < humans {
		r.users = append(r.users, newUser(t, tx))
	}
	r.check()
	return r
}

func (r *run) check() {
	checkMarker(r.t, r.tx, r.h, r.users)
	got := waitTimes(r.t, r.tx, r.h.g.ID)
	if len(got) != len(r.model) {
		r.t.Fatalf("in %T the waits are %v, want %v", r.h.g.State, got, r.model)
	}
	for u, since := range r.model {
		if g, ok := got[u]; !ok || !g.Equal(since) {
			r.t.Fatalf("in %T user %d waits since %v (waiting: %t), want %v", r.h.g.State, u, g, ok, since)
		}
	}
}

// step makes one change at a new instant, which it returns, and checks it.
func (r *run) step(change func(at time.Time)) time.Time {
	before := r.h.g.State
	waitedBefore := engine.WaitingOn(before)
	at := r.clk.tick()
	change(at)
	next := map[engine.PlayerID]time.Time{}
	for _, p := range engine.WaitingOn(r.h.g.State) {
		if !slices.Contains(waitedBefore, p) {
			next[p] = at
			continue
		}
		old, ok := r.model[p]
		if !ok {
			r.t.Fatalf("user %d was waited on before a change and has no recorded wait", p)
		}
		next[p] = old
		r.kept++
	}
	r.model = next
	r.check()
	return at
}

func (r *run) table(player engine.PlayerID, action engine.TableAction) time.Time {
	return r.step(func(at time.Time) { r.h.mustAt(at, player, action) })
}

// playOne makes one random legal move as one step. It reports false, with no
// instant, when no move is due.
func (r *run) playOne(rng *rand.Rand) (time.Time, bool) {
	seat, ok := engine.ToAct(r.h.g.State)
	if !ok {
		return time.Time{}, false
	}
	legal := engine.LegalActions(r.h.g.State)
	if len(legal) == 0 {
		r.t.Fatalf("seat %d is to act and has no legal action", seat)
	}
	action := legal[rng.IntN(len(legal))]
	return r.step(func(at time.Time) { r.h.moveAt(at, seat, action) }), true
}

// play makes up to n moves. A negative n plays to the end.
func (r *run) play(rng *rand.Rand, n int) {
	for ; n != 0; n-- {
		if _, ok := r.playOne(rng); !ok {
			return
		}
	}
}

// playUntil makes moves, one step each, until done holds of the state. It fails
// if no move is due before then.
func (r *run) playUntil(rng *rand.Rand, done func(engine.State) bool) {
	for !done(r.h.g.State) {
		if _, ok := r.playOne(rng); !ok {
			r.t.Fatalf("no move is due in a %T, and the stop does not hold", r.h.g.State)
		}
	}
}

func (r *run) due(user engine.PlayerID) bool {
	return slices.Contains(engine.WaitingOn(r.h.g.State), user)
}

// startAndCheck starts a full, ready game, and requires the wait of whoever
// must bid first, a human, to begin at the instant of the start, and nobody to
// be marked when an AI player must.
func (r *run) startAndCheck() {
	startAt := r.table(r.users[0], startGame(r.h.g.State))
	if _, ok := r.h.g.State.(engine.Bidding); !ok {
		r.t.Fatalf("a started game is in %T, want bidding", r.h.g.State)
	}
	due := engine.WaitingOn(r.h.g.State)
	got := waitTimes(r.t, r.tx, r.h.g.ID)
	if len(got) != len(due) {
		r.t.Fatalf("after the start the waits are %v, the human due is %v", got, due)
	}
	for _, p := range due {
		if !got[p].Equal(startAt) {
			r.t.Fatalf("the wait of user %d begins at %v, the start was at %v", p, got[p], startAt)
		}
	}
}

// runFrom returns a run that goes on from a stored game, such as a copy of
// the fixture game, whose humans are users. The clock goes on from the
// instant the game reached its present state, at, which begins the wait of
// whoever it is waiting on.
func runFrom(t tb, tx pgx.Tx, g storage.Game, users []engine.PlayerID, at time.Time) *run {
	r := &run{
		t:     t,
		tx:    tx,
		h:     tableFrom(t, tx, g),
		users: users,
		clk:   &clock{now: at},
		model: map[engine.PlayerID]time.Time{},
	}
	for _, p := range engine.WaitingOn(g.State) {
		r.model[p] = at
	}
	r.check()
	return r
}

// playInTwoParts drives a game in two parts, checking the marker and the times after
// every saved change, and returns the number of waits that continued across a
// change of the card game. The first part runs from the game's creation, through
// a stand-in taking a seat and the human taking it back, to the end of the
// round then in play. The second is the last round of a copy of a finished
// game, with the first part's people in the seats they held when it started,
// played to the finish.
func playInTwoParts(t *testing.T, tx pgx.Tx, n int) int {
	r := newRun(t, tx, seedFrom(200+n), 3)
	host, u2, u3 := r.users[0], r.users[1], r.users[2]
	rng := rand.New(rand.NewPCG(uint64(n), 99))

	r.table(u2, engine.Join{})
	r.table(u3, engine.Join{})
	r.table(u3, engine.SetReady{Ready: true})
	r.table(u3, engine.Leave{})
	r.table(u3, engine.Join{})
	// A change of the line-up clears the ready marks.
	r.table(host, engine.AddAI{AI: cautious})
	for _, u := range r.users {
		r.table(u, engine.SetReady{Ready: true})
	}
	r.table(u2, engine.SetReady{Ready: false})
	r.table(u2, engine.SetReady{Ready: true})
	// The game is full and ready, and waits on nobody.
	if got := markedUsers(t, tx, r.h.g.ID); len(got) != 0 {
		t.Fatalf("a full, ready unstarted game has the seats of %v marked", got)
	}
	r.startAndCheck()
	keptAtStart := r.kept
	seatsAtStart := seatsIn(t, r.h.g.State)

	r.play(rng, 40)
	// Leaving a started game while due ends the wait: the seat becomes an
	// AI's and is never marked.
	for !r.due(u2) {
		r.play(rng, 1)
	}
	r.table(u2, engine.Leave{StandIn: standIn})
	r.play(rng, 30)
	// The seats are written afresh when one is taken back, and the wait of
	// another human keeps its instant.
	for len(engine.WaitingOn(r.h.g.State)) == 0 {
		r.play(rng, 1)
	}
	keptBefore := r.kept
	r.table(u2, engine.TakeSeatBack{})
	acrossReturn := r.kept - keptBefore
	if acrossReturn == 0 {
		t.Fatal("no wait continued across the return")
	}
	round := roundOf(r.h.g.State)
	if round == 0 || round >= engine.Rounds {
		t.Fatalf("the first part stands in round %d, want one before the last", round)
	}
	r.playUntil(rng, storagetest.RoundBegun(round+1))
	kept := r.kept - keptAtStart - acrossReturn

	// The second part begins when the first part's clock has reached.
	at := r.clk.now
	g := storagetest.CopyFinished(t, tx, storagetest.Copy{
		Name:    "test game",
		Host:    host,
		Seats:   seatsAtStart,
		Created: at,
		Started: at,
		Round:   engine.Rounds,
	})
	r = runFrom(t, tx, g, r.users, at)
	r.playUntil(rng, storagetest.Finished)

	if r.h.g.State.Phase() != engine.PhaseFinished {
		t.Fatalf("the game ended in phase %d, want finished", r.h.g.State.Phase())
	}
	if got := markedUsers(t, tx, r.h.g.ID); len(got) != 0 {
		t.Fatalf("a finished game still waits on %v", got)
	}
	return kept + r.kept
}

func TestMarkerMatchesEngineThroughPlay(t *testing.T) {
	t.Parallel()
	// One fixed game: each saved change is checked with several queries,
	// which is slow under the race detector.
	if playInTwoParts(t, testdb.Tx(t), 0) == 0 {
		t.Fatalf("no wait continued across a move of the card game, so the test did not exercise it")
	}
}

// roundOf returns the number of the round a state is in, or 0 for a state
// outside a round.
func roundOf(state engine.State) int {
	switch s := state.(type) {
	case engine.Bidding:
		return s.Number
	case engine.TrumpSelection:
		return s.Number
	case engine.Playing:
		return s.Number
	case engine.Pregame, engine.Finished:
	}
	return 0
}
