//go:build integration

package gameservice_test

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// players returns the given players sorted, each once.
func players(in ...[]engine.PlayerID) []engine.PlayerID {
	var out []engine.PlayerID
	for _, l := range in {
		out = append(out, l...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// sameWaited requires waited to hold exactly the wanted players, each once.
func sameWaited(t *testing.T, what string, got []engine.PlayerID, want ...engine.PlayerID) {
	t.Helper()
	g := slices.Clone(got)
	slices.Sort(g)
	if !slices.Equal(g, players(want)) {
		t.Fatalf("%s: Waited is %v, want %v, each once", what, got, players(want))
	}
}

// humansDue returns the human whose move is due in the view, if any. An AI
// player's move, including one for a human who left, is nobody's.
func humansDue(t *testing.T, v engine.View) []engine.PlayerID {
	t.Helper()
	seat, ok := toAct(v)
	if !ok {
		return nil
	}
	if h, ok := seatsOf(t, v)[seat].(engine.Human); ok {
		return []engine.PlayerID{h.Player}
	}
	return nil
}

func (e *env) waiting(player engine.PlayerID) []storage.GameID {
	e.t.Helper()
	got, err := e.svc.WaitingGames(e.t.Context(), player)
	if err != nil {
		e.t.Fatalf("WaitingGames(%d): %v", player, err)
	}
	fromStorage, err := storage.WaitingGames(e.t.Context(), e.pool, player)
	if err != nil {
		e.t.Fatalf("storage.WaitingGames(%d): %v", player, err)
	}
	if !slices.Equal(got, fromStorage) {
		e.t.Fatalf("the service lists %v for %d, storage lists %v", got, player, fromStorage)
	}
	return got
}

// requireNotListed requires the game to be in none of the players' lists.
func (e *env) requireNotListed(what string, id storage.GameID, ps ...engine.PlayerID) {
	e.t.Helper()
	for _, p := range ps {
		if slices.Contains(e.waiting(p), id) {
			e.t.Fatalf("%s: game %d is in the list of user %d", what, id, p)
		}
	}
}

// requireListedAsDue requires the game to be in the list of each player exactly
// when they are the human due.
func (e *env) requireListedAsDue(what string, id storage.GameID, due []engine.PlayerID, ps ...engine.PlayerID) {
	e.t.Helper()
	for _, p := range ps {
		if listed := slices.Contains(e.waiting(p), id); listed != slices.Contains(due, p) {
			e.t.Fatalf("%s: user %d listed: %t, due: %t", what, p, listed, slices.Contains(due, p))
		}
	}
}

func (e *env) requireNoChange(what string, c gameservice.Change, version int64) {
	e.t.Helper()
	if len(c.Events) != 0 || c.Version != version || c.Deleted {
		e.t.Fatalf("%s: changed the game: %+v", what, c)
	}
	sameWaited(e.t, what, c.Waited)
}

// fullPregame returns an unstarted game of two humans and two AI players, with
// nobody ready.
func (e *env) fullPregame() (storage.GameID, engine.PlayerID, engine.PlayerID) {
	e.t.Helper()
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	return id, host, guest
}

// tableAt is a table change made at the chosen instant.
func (e *env) tableAt(id storage.GameID, player engine.PlayerID, action engine.TableAction, at time.Time) {
	e.t.Helper()
	before := e.view(id, player).Version
	c, err := e.svc.ChangeTable(e.t.Context(), id, player, before, action, at)
	if err != nil {
		e.t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	e.checkStep(id, player, before, c)
}

// moveAt is a move made at the chosen instant.
func (e *env) moveAt(id storage.GameID, player engine.PlayerID, action engine.Action, at time.Time) {
	e.t.Helper()
	before := e.view(id, player).Version
	c, err := e.svc.Move(e.t.Context(), id, player, before, action, at)
	if err != nil {
		e.t.Fatalf("player %d: %+v refused: %v", player, action, err)
	}
	e.checkStep(id, player, before, c)
}

// advanceToHumanAt makes AI moves, all at the chosen instant, until the
// human's seat is to act.
func (e *env) advanceToHumanAt(id storage.GameID, human engine.PlayerID, at time.Time) {
	e.t.Helper()
	for range 20 {
		v := e.view(id, human)
		if seat, ok := toAct(v.View); ok {
			if mine, seated := viewerOf(v.View).Seat(); seated && mine == seat {
				return
			}
		}
		c, err := attemptAIMove(e.t.Context(), e.svc, id, at)
		if err != nil {
			e.t.Fatalf("an AI move: %v", err)
		}
		e.checkStep(id, human, v.Version, c)
	}
	e.t.Fatalf("the human was not to act after 20 AI moves")
}

// startedAt returns a started game hosted by the host, who is its only human,
// with every change made at the chosen instant, advanced until the host is due.
func (e *env) startedAt(host engine.PlayerID, at time.Time) storage.GameID {
	e.t.Helper()
	created, err := e.svc.CreateGame(e.t.Context(), host, "table", false)
	if err != nil {
		e.t.Fatal(err)
	}
	for range engine.Seats - 1 {
		e.tableAt(created.ID, host, engine.AddAI{AI: ai.Default()}, at)
	}
	e.tableAt(created.ID, host, engine.SetReady{Ready: true}, at)
	e.tableAt(created.ID, host, engine.StartGame{}, at)
	e.advanceToHumanAt(created.ID, host, at)
	return created.ID
}

// waitModel is a wait of one user, as the specification orders them: the
// earlier the beginning, the earlier the place, and the lower id on a tie.
type waitModel struct {
	id    storage.GameID
	began time.Time
}

func ordered(ws []waitModel) []storage.GameID {
	s := slices.Clone(ws)
	slices.SortFunc(s, func(a, b waitModel) int {
		if c := a.began.Compare(b.began); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	ids := make([]storage.GameID, len(s))
	for i, w := range s {
		ids[i] = w.id
	}
	return ids
}

func TestACreatedPregameIsInNobodysList(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	host := e.user()
	if _, err := e.svc.CreateGame(t.Context(), host, "table", false); err != nil {
		t.Fatal(err)
	}
	if got := e.waiting(host); len(got) != 0 {
		t.Fatalf("the host's list is %v, want none", got)
	}
}

func TestPregameChangesWaitOnNobody(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()

	c := e.table(id, guest, engine.Join{})
	sameWaited(t, "a join", c.Waited)
	e.requireNotListed("a join", id, host, guest)

	c = e.table(id, host, engine.SetReady{Ready: true})
	sameWaited(t, "the host's ready mark", c.Waited)
	e.requireNotListed("the host's ready mark", id, host, guest)

	before := e.view(id, host).Version
	c, err := e.svc.ChangeTable(t.Context(), id, host, before, engine.SetReady{Ready: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e.requireNoChange("a second ready mark", c, before)

	c = e.table(id, guest, engine.SetReady{Ready: true})
	sameWaited(t, "the last ready mark of an unstarted game with free seats", c.Waited)
	e.requireNotListed("the last ready mark", id, host, guest)

	c = e.table(id, guest, engine.SetReady{Ready: false})
	sameWaited(t, "taking back a ready mark", c.Waited)
	e.requireNotListed("taking back a ready mark", id, host, guest)
}

func TestWaitedOfTheLastReadyMarkOfAFullPregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, guest := e.fullPregame()

	c := e.table(id, host, engine.SetReady{Ready: true})
	sameWaited(t, "the host's ready mark", c.Waited)

	c = e.table(id, guest, engine.SetReady{Ready: true})
	sameWaited(t, "the last ready mark", c.Waited)
	e.requireNotListed("a full, ready unstarted game", id, host, guest)
}

func TestWaitedOfAGameStarting(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	// The deal is random, so the first bidder is sometimes an AI player: run
	// several starts.
	for range 6 {
		id, host, guest := e.fullPregame()
		e.table(id, host, engine.SetReady{Ready: true})
		e.table(id, guest, engine.SetReady{Ready: true})

		c := e.table(id, host, engine.StartGame{})
		due := humansDue(t, e.view(id, host).View)
		sameWaited(t, "starting", c.Waited, due...)
		e.requireListedAsDue("starting", id, due, host, guest)
		if c.AIDue == (len(due) == 1) {
			t.Fatalf("AIDue is %t with human due %v", c.AIDue, due)
		}
	}
}

// humanTurn makes AI moves until a human is due, and returns that human.
func (e *env) humanTurn(id storage.GameID, viewer engine.PlayerID) engine.PlayerID {
	e.t.Helper()
	for range 40 {
		due := humansDue(e.t, e.view(id, viewer).View)
		if len(due) == 1 {
			return due[0]
		}
		e.aiMove(id, viewer)
	}
	e.t.Fatal("no human was due after 40 AI moves")
	return 0
}

func TestWaitedOfABidAndOfACard(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)

	check := func(what string) {
		t.Helper()
		mover := e.humanTurn(id, users[0])
		c := e.move(id, mover, legalMove(t, e.view(id, mover).View))
		due := humansDue(t, e.view(id, mover).View)
		sameWaited(t, what, c.Waited, append([]engine.PlayerID{mover}, due...)...)
		e.requireListedAsDue(what, id, due, users...)
	}

	if _, ok := e.view(id, users[0]).View.(engine.BiddingView); !ok {
		t.Fatalf("a started game is in %T, want bidding", e.view(id, users[0]).View)
	}
	check("a bid")
	for range 60 {
		if _, ok := e.view(id, users[0]).View.(engine.PlayingView); ok {
			break
		}
		check("a move before the cards")
	}
	if _, ok := e.view(id, users[0]).View.(engine.PlayingView); !ok {
		t.Fatalf("the game did not come to the cards")
	}
	for range 8 {
		check("a card")
	}
}

func TestWaitedOfAnAIMove(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	human := users[0]

	aiMoves := 0
	for range 40 {
		v := e.view(id, human)
		if len(humansDue(t, v.View)) == 1 {
			// With a human due there is no AI move to make.
			turn, err := e.svc.ReadAITurn(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if turn.Due {
				t.Fatal("an AI is said to be due with a human to act")
			}
			e.move(id, human, legalMove(t, v.View))
			continue
		}
		// The game waited on nobody before an AI's move, so it waits on
		// whoever is due after it.
		c := e.aiMove(id, human)
		aiMoves++
		due := humansDue(t, e.view(id, human).View)
		sameWaited(t, "an AI move", c.Waited, due...)
		e.requireListedAsDue("an AI move", id, due, human)
	}
	if aiMoves == 0 {
		t.Fatal("no AI move was made")
	}
}

func TestWaitedOfALeaveThatDeletesThePregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	id, host := e.pregame()
	c, err := e.svc.ChangeTable(t.Context(), id, host, e.view(id, host).Version, engine.Leave{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !c.Deleted || c.Version != 0 {
		t.Fatalf("the last human leaving: %+v, want a deleted game", c)
	}
	sameWaited(t, "the last human leaving an unready unstarted game", c.Waited)
	if got := e.waiting(host); len(got) != 0 {
		t.Fatalf("the list after the game is gone is %v", got)
	}

	id, host = e.pregame()
	e.table(id, host, engine.SetReady{Ready: true})
	c, err = e.svc.ChangeTable(t.Context(), id, host, e.view(id, host).Version, engine.Leave{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !c.Deleted {
		t.Fatalf("the last human leaving: %+v, want a deleted game", c)
	}
	sameWaited(t, "the last human leaving a ready unstarted game", c.Waited)
}

func TestWaitedOfALeaveThatLeavesThePregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	c := e.table(id, guest, engine.Leave{})
	if c.Deleted {
		t.Fatal("a guest leaving deleted the game")
	}
	sameWaited(t, "a guest leaving", c.Waited)
	e.requireNotListed("a guest leaving", id, host, guest)
}

func TestWaitedOfADelete(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	c, err := e.svc.Delete(t.Context(), id, host, e.view(id, host).Version, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !c.Deleted {
		t.Fatalf("Delete: %+v, want a deleted game", c)
	}
	sameWaited(t, "deleting an unstarted game", c.Waited)

	// A full game that is ready to be started.
	id, host, guest = e.fullPregame()
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, guest, engine.SetReady{Ready: true})
	c, err = e.svc.Delete(t.Context(), id, host, e.view(id, host).Version, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sameWaited(t, "deleting a ready unstarted game", c.Waited)

	// A started game: those it was waiting on before.
	id, users := e.started(2)
	v := e.view(id, users[0])
	c, err = e.svc.Delete(t.Context(), id, users[0], v.Version, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sameWaited(t, "deleting a started game", c.Waited, humansDue(t, v.View)...)
	for _, p := range users {
		if got := e.waiting(p); len(got) != 0 {
			t.Fatalf("user %d is still waited on in %v", p, got)
		}
	}
}

func TestServiceWaitingGamesAgreesWithStorageAndOrdersByWait(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	u := e.user()
	if got := e.waiting(u); len(got) != 0 {
		t.Fatalf("a user with no seats has the list %v", got)
	}

	// An unstarted game the user hosts is never listed.
	if _, err := e.svc.CreateGame(t.Context(), u, "pregame", false); err != nil {
		t.Fatal(err)
	}
	if got := e.waiting(u); len(got) != 0 {
		t.Fatalf("an unstarted game is listed: %v", got)
	}

	// The waits begin at chosen instants, not in the order of the games'
	// ids. The last two begin at the same instant.
	t0 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	hours := []time.Duration{3, 1, 2, 1}
	var waits []waitModel
	for _, h := range hours {
		at := t0.Add(h * time.Hour)
		waits = append(waits, waitModel{id: e.startedAt(u, at), began: at})
		if got, want := e.waiting(u), ordered(waits); !slices.Equal(got, want) {
			t.Fatalf("the list is %v, want %v", got, want)
		}
	}

	// The user moves in the game at the head of the list, at instants later
	// than every wait so far. A move that leaves them due again keeps the
	// wait and its place; otherwise the wait ends and, once the user is due
	// again, a later one begins and the game goes last.
	clock := t0.Add(10 * time.Hour)
	for round := range 6 {
		head := waitModel{id: ordered(waits)[0]}
		clock = clock.Add(time.Hour)
		e.moveAt(head.id, u, legalMove(t, e.view(head.id, u).View), clock)
		if len(humansDue(t, e.view(head.id, u).View)) == 1 {
			if got, want := e.waiting(u), ordered(waits); !slices.Equal(got, want) {
				t.Fatalf("round %d: after a move that left the user due the list is %v, want %v", round, got, want)
			}
			continue
		}
		var rest []waitModel
		for _, w := range waits {
			if w.id != head.id {
				rest = append(rest, w)
			}
		}
		if got, want := e.waiting(u), ordered(rest); !slices.Equal(got, want) {
			t.Fatalf("round %d: after a move that ended the wait the list is %v, want %v", round, got, want)
		}
		clock = clock.Add(time.Hour)
		e.advanceToHumanAt(head.id, u, clock)
		waits = append(rest, waitModel{id: head.id, began: clock})
		if got, want := e.waiting(u), ordered(waits); !slices.Equal(got, want) {
			t.Fatalf("round %d: after the user is due again the list is %v, want %v", round, got, want)
		}
	}

	last := ordered(waits)[len(waits)-1]
	if _, err := e.svc.Delete(t.Context(), last, u, e.view(last, u).Version, time.Now()); err != nil {
		t.Fatal(err)
	}
	var kept []waitModel
	for _, w := range waits {
		if w.id != last {
			kept = append(kept, w)
		}
	}
	if got, want := e.waiting(u), ordered(kept); !slices.Equal(got, want) {
		t.Fatalf("after a delete the list is %v, want %v", got, want)
	}
}
