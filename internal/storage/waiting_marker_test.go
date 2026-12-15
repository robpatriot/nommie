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
	created, err := storage.CreateGame(t.Context(), tx, "test game", pregame)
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
	t       tb
	tx      pgx.Tx
	h       *table
	users   []engine.PlayerID
	clk     *clock
	model   map[engine.PlayerID]time.Time
	kept    int // waits that continued across a change
	trump   int // of those, the last bidder's, who won the bidding
	led     int // of those, the last player's of a trick, who won it
	startAt time.Time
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
		_, wasBidding := before.(engine.Bidding)
		_, nowTrump := r.h.g.State.(engine.TrumpSelection)
		if wasBidding && nowTrump {
			r.trump++
		}
		// A play that completes a trick, with the round going on, leaves the
		// winner to lead: a wait that continues across it is the last player's,
		// who won.
		wasPlay, wasPlaying := before.(engine.Playing)
		nowPlay, nowPlaying := r.h.g.State.(engine.Playing)
		if wasPlaying && nowPlaying && len(nowPlay.Tricks) > len(wasPlay.Tricks) {
			r.led++
		}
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
	return r.playChosen(func(_ engine.State, legal []engine.Action) engine.Action {
		return legal[rng.IntN(len(legal))]
	})
}

// playChosen makes the legal move that choose picks as one step. It reports
// false, with no instant, when no move is due.
func (r *run) playChosen(choose func(state engine.State, legal []engine.Action) engine.Action) (time.Time, bool) {
	seat, ok := engine.ToAct(r.h.g.State)
	if !ok {
		return time.Time{}, false
	}
	legal := engine.LegalActions(r.h.g.State)
	if len(legal) == 0 {
		r.t.Fatalf("seat %d is to act and has no legal action", seat)
	}
	action := choose(r.h.g.State, legal)
	if !slices.Contains(legal, action) {
		r.t.Fatalf("seat %d was given %#v, which is not a legal move", seat, action)
	}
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

// start fills the game to the given number of humans, with AI players in the
// other seats, marks everyone ready and starts the game.
func (r *run) start() {
	host := r.users[0]
	for _, u := range r.users[1:] {
		r.table(u, engine.Join{})
	}
	for range engine.Seats - len(r.users) {
		r.table(host, engine.AddAI{AI: cautious})
	}
	for _, u := range r.users {
		r.table(u, engine.SetReady{Ready: true})
	}
	r.startAndCheck()
}

// startAndCheck starts a full, ready game, and requires the wait of whoever
// must bid first, a human, to begin at the instant of the start, and nobody to
// be marked when an AI player must.
func (r *run) startAndCheck() {
	r.startAt = r.table(r.users[0], startGame(r.h.g.State))
	if _, ok := r.h.g.State.(engine.Bidding); !ok {
		r.t.Fatalf("a started game is in %T, want bidding", r.h.g.State)
	}
	due := engine.WaitingOn(r.h.g.State)
	got := waitTimes(r.t, r.tx, r.h.g.ID)
	if len(got) != len(due) {
		r.t.Fatalf("after the start the waits are %v, the human due is %v", got, due)
	}
	for _, p := range due {
		if !got[p].Equal(r.startAt) {
			r.t.Fatalf("the wait of user %d begins at %v, the start was at %v", p, got[p], r.startAt)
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

func startedRun(t tb, tx pgx.Tx, seed engine.Seed, humans int) *run {
	r := newRun(t, tx, seed, humans)
	r.start()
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
	// Leaving a started game: the seat becomes an AI's and is never marked.
	r.table(u2, engine.Leave{StandIn: standIn})
	r.play(rng, 30)
	r.table(u2, engine.TakeSeatBack{})
	round := roundOf(r.h.g.State)
	if round == 0 || round >= engine.Rounds {
		t.Fatalf("the first part stands in round %d, want one before the last", round)
	}
	r.playUntil(rng, storagetest.RoundBegun(round+1))
	kept := r.kept - keptAtStart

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

func TestNoSeatOfAPregameIsEverMarked(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	r := newRun(t, tx, seedFrom(305), 2)
	host, guest := r.users[0], r.users[1]
	none := func(step string) {
		t.Helper()
		if got := markedUsers(t, tx, r.h.g.ID); len(got) != 0 {
			t.Fatalf("after %s the seats of %v are marked", step, got)
		}
		for _, u := range r.users {
			list, err := storage.WaitingGames(t.Context(), tx, u)
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != 0 {
				t.Fatalf("after %s user %d is waited on in %v", step, u, list)
			}
		}
	}
	none("creation")
	r.table(guest, engine.Join{})
	none("a join")
	r.table(host, engine.AddAI{AI: cautious})
	r.table(host, engine.AddAI{AI: reckless})
	none("two AI players")
	r.table(host, engine.SetReady{Ready: true})
	none("the host marking ready")
	r.table(guest, engine.SetReady{Ready: true})
	none("every human marking ready, at a full table")
	r.table(guest, engine.SetReady{Ready: false})
	none("a ready mark withdrawn")
	r.table(guest, engine.Leave{})
	none("a leave")
}

func TestMarkerOfAnAbandonedGame(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, users := startedGameAfter(t, tx, 301, 9)
	checkMarker(t, tx, h, users)
	for _, u := range users {
		h.must(u, engine.Leave{StandIn: standIn})
		checkMarker(t, tx, h, users)
	}
	if h.g.State.Phase() != engine.PhaseAbandoned {
		t.Fatalf("phase %d, want abandoned", h.g.State.Phase())
	}
	if got := markedUsers(t, tx, h.g.ID); len(got) != 0 {
		t.Fatalf("an abandoned game waits on %v", got)
	}
}

func TestMarkerWhenAHumanLeavesWhileDueAndTakesTheSeatBack(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	r := startedRun(t, tx, seedFrom(302), 2)
	rng := rand.New(rand.NewPCG(3, 4))
	// Play on until a human is due, so that the leave removes a live wait.
	for len(engine.WaitingOn(r.h.g.State)) == 0 {
		if _, ok := r.playOne(rng); !ok {
			t.Fatal("the game ended before a human was due")
		}
	}
	due := engine.WaitingOn(r.h.g.State)[0]
	r.table(due, engine.Leave{StandIn: standIn})
	if slices.Contains(markedUsers(t, tx, r.h.g.ID), due) {
		t.Fatalf("user %d left and is still waited on", due)
	}
	list, err := storage.WaitingGames(t.Context(), tx, due)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(list, r.h.g.ID) {
		t.Fatalf("a player who left is still listed the game")
	}
	for range 40 {
		if _, ok := r.playOne(rng); !ok {
			break
		}
		if slices.Contains(markedUsers(t, tx, r.h.g.ID), due) {
			t.Fatalf("user %d is away and waited on", due)
		}
	}
	r.table(due, engine.TakeSeatBack{})
	for !r.due(due) {
		if _, ok := r.playOne(rng); !ok {
			t.Fatal("the game ended before the returned human was due")
		}
	}
	if !slices.Contains(markedUsers(t, tx, r.h.g.ID), due) {
		t.Fatalf("user %d took the seat back, is due and is not waited on", due)
	}
}

func TestWaitBeginsAtTheChangeThatMadeTheHumanDueAndEndsWhenTheyMove(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	r := startedRun(t, tx, seedFrom(311), 1)
	u := r.users[0]
	rng := rand.New(rand.NewPCG(5, 6))

	since := r.startAt
	for !r.due(u) {
		at, ok := r.playOne(rng)
		if !ok {
			t.Fatal("the game ended before the human was due")
		}
		since = at
	}
	requireWaitSince(t, tx, r.h.g.ID, u, since)

	// The human moves, until a move leaves them not due.
	for r.due(u) {
		if _, ok := r.playOne(rng); !ok {
			t.Fatal("the game ended")
		}
	}
	if slices.Contains(markedUsers(t, tx, r.h.g.ID), u) {
		t.Fatalf("user %d moved, was not due again and is still waited on", u)
	}

	var again time.Time
	for !r.due(u) {
		at, ok := r.playOne(rng)
		if !ok {
			t.Fatal("the game ended before the human was due again")
		}
		again = at
	}
	requireWaitSince(t, tx, r.h.g.ID, u, again)
	if !again.After(since) {
		t.Fatalf("the later wait is dated %v, the earlier %v", again, since)
	}
}

func TestWaitKeepsItsInstantWhileAnotherHumanLeavesAndTakesTheSeatBack(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	r := startedRun(t, tx, seedFrom(330), 2)
	host, other := r.users[0], r.users[1]
	rng := rand.New(rand.NewPCG(7, 8))

	since := r.startAt
	for !r.due(host) {
		at, ok := r.playOne(rng)
		if !ok {
			t.Fatal("the game ended before the host was due")
		}
		since = at
	}
	requireWaitSince(t, tx, r.h.g.ID, host, since)

	r.table(other, engine.Leave{StandIn: standIn})
	requireWaitSince(t, tx, r.h.g.ID, host, since)
	r.table(other, engine.TakeSeatBack{})
	requireWaitSince(t, tx, r.h.g.ID, host, since)
}

func TestWaitOfAPlayerWhoWinsATrickAndLeadsNextKeepsItsInstant(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// With four humans every move is a human's. The player who makes the last
	// bid and wins the bidding chooses trump, and the player who plays the last
	// card of a trick and wins it leads the next: each is waited on before and
	// after, and run checks the instant is unchanged. The moves are chosen so
	// that both happen in the first round.
	r := startedRun(t, tx, seedFrom(320), 4)
	for r.trump == 0 || r.led == 0 {
		if roundOf(r.h.g.State) != 1 {
			t.Fatalf("round 1 ended with %d last bidders choosing trump and %d last players leading next, want at least one of each",
				r.trump, r.led)
		}
		if _, ok := r.playChosen(lastToActWins); !ok {
			t.Fatalf("no move is due in %T", r.h.g.State)
		}
	}
}

// lastToActWins chooses moves that make the last bidder win the bidding, and
// the last player of a trick win it whenever a card in their hand can.
func lastToActWins(state engine.State, legal []engine.Action) engine.Action {
	switch s := state.(type) {
	case engine.Bidding:
		// Bids of 0 then 1 are always allowed in round 1: no seat has bid 0
		// before, and a total of 1 is not the hand size of 13 that the dealer,
		// who bids last, may not bring it to.
		if len(s.Bids) == engine.Seats-1 {
			return engine.Bid{Tricks: 1}
		}
		return engine.Bid{Tricks: 0}
	case engine.Playing:
		if len(s.Plays) == engine.Seats-1 {
			best := s.Plays[0]
			for _, card := range s.Plays[1:] {
				if engine.Beats(card, best, s.Trump) {
					best = card
				}
			}
			for _, action := range legal {
				if engine.Beats(action.(engine.PlayCard).Card, best, s.Trump) {
					return action
				}
			}
		}
	case engine.Pregame, engine.TrumpSelection, engine.Finished, engine.Abandoned:
	}
	return legal[0]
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
	case engine.Pregame, engine.Finished, engine.Abandoned:
	}
	return 0
}
