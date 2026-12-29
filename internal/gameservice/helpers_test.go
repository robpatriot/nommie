//go:build integration

package gameservice_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	mathrand "math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

// missingGame is an id no test game has: ids come from a sequence that does
// not reach it in a fresh database.
const missingGame storage.GameID = 1 << 50

// env is a service on a database of the test's own.
type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *gameservice.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith is newEnv with player making every AI move, or, when it is nil,
// each AI seat played by its labels.
func newEnvWith(t *testing.T, player ai.Player) *env {
	t.Helper()
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Every game's seed is drawn at random, so a failure names the seeds that
	// let it be replayed. Cleanups run last in, first out, so this runs before
	// the pool closes.
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		rows, err := pool.Query(context.Background(), "SELECT id, seed FROM games ORDER BY id")
		if err != nil {
			t.Logf("reading the seeds of the games: %v", err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var seed []byte
			if err := rows.Scan(&id, &seed); err != nil {
				t.Logf("reading a seed: %v", err)
				return
			}
			t.Logf("game %d has seed %x", id, seed)
		}
	})
	return &env{t: t, pool: pool, svc: gameservice.New(pool, log, player)}
}

// advanceUntil makes legal human moves and AI moves until done is true of the
// human's view. It fails if that does not happen within a bounded number of
// steps.
func (e *env) advanceUntil(id storage.GameID, human engine.PlayerID, done func(engine.View) bool) gameservice.Viewed {
	e.t.Helper()
	for range 200 {
		v := e.view(id, human)
		if done(v.View) {
			return v
		}
		seat, ok := toAct(v.View)
		if !ok {
			e.t.Fatalf("no one is to act in a %T, and the wanted situation did not arise", v.View)
		}
		if mine, seated := viewerOf(v.View).Seat(); seated && mine == seat {
			e.move(id, human, legalMove(e.t, v.View))
		} else {
			e.aiMove(id, human)
		}
	}
	e.t.Fatalf("the wanted situation did not arise in 200 steps")
	return gameservice.Viewed{}
}

func (e *env) user() engine.PlayerID {
	e.t.Helper()
	var id engine.PlayerID
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		name := rand.Text()
		user, err := storage.CreateUser(e.t.Context(), tx, storage.NewUser{
			Subject:     name,
			Email:       name + "@example.test",
			DisplayName: name[:12],
		})
		id = user.ID
		return err
	})
	if err != nil {
		e.t.Fatalf("creating a user: %v", err)
	}
	return id
}

// makeAdmin makes the user an admin, as a grant would, but records nothing
// in the audit log.
func (e *env) makeAdmin(id engine.PlayerID) {
	e.t.Helper()
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return storage.SetUserAdmin(e.t.Context(), tx, id, true)
	})
	if err != nil {
		e.t.Fatalf("making user %d an admin: %v", id, err)
	}
}

// pregame creates a user and an unstarted game they host.
func (e *env) pregame() (storage.GameID, engine.PlayerID) {
	e.t.Helper()
	host := e.user()
	created, err := e.svc.CreateGame(e.t.Context(), host, "table", false)
	if err != nil {
		e.t.Fatalf("creating a game: %v", err)
	}
	if created.Version != 1 {
		e.t.Fatalf("a new game is at version %d, want 1", created.Version)
	}
	return created.ID, host
}

func (e *env) view(id storage.GameID, player engine.PlayerID) gameservice.Viewed {
	e.t.Helper()
	v, err := e.svc.View(e.t.Context(), id, player)
	if err != nil {
		e.t.Fatalf("viewing game %d: %v", id, err)
	}
	return v
}

// table makes a change to the table at the game's current version, and
// requires it to succeed with a version that agrees with its events, or 0 and
// no game left if it deleted the game.
func (e *env) table(id storage.GameID, player engine.PlayerID, action engine.TableAction) gameservice.Change {
	e.t.Helper()
	before := e.view(id, player).Version
	c, err := e.svc.ChangeTable(e.t.Context(), id, player, before, action, time.Now())
	if err != nil {
		e.t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
	if c.Deleted {
		if c.Version != 0 {
			e.t.Fatalf("a deleted game is at version %d, want 0", c.Version)
		}
		if _, err := e.svc.View(e.t.Context(), id, player); !errors.Is(err, storage.ErrNoGame) {
			e.t.Fatalf("viewing a deleted game: %v, want ErrNoGame", err)
		}
		return c
	}
	e.checkStep(id, player, before, c)
	return c
}

// checkStep requires a change's version to follow from its events and to be
// the one a view then reports, and returns that view.
func (e *env) checkStep(id storage.GameID, viewer engine.PlayerID, before int64, c gameservice.Change) gameservice.Viewed {
	e.t.Helper()
	want := before
	if len(c.Events) > 0 {
		want = before + 1
	}
	if c.Version != want {
		e.t.Fatalf("a change with %d events moved version %d to %d, want %d", len(c.Events), before, c.Version, want)
	}
	after := e.view(id, viewer)
	if after.Version != want {
		e.t.Fatalf("the change reported version %d but View reports %d", want, after.Version)
	}
	return after
}

// step makes the move that is due in a game whose current view, as viewer
// sees it, is v, and returns the change and viewer's view after it. A seat
// holding a human moves by a legal move from that human's own view, and one
// holding an AI moves by the AI's three steps. Every view it uses is read from the
// database, but v is not read again: a test that plays a whole game passes
// on each view it is returned, which is the game as the next move finds it.
func (e *env) step(id storage.GameID, viewer engine.PlayerID, v gameservice.Viewed) (gameservice.Change, gameservice.Viewed) {
	e.t.Helper()
	seat, ok := toAct(v.View)
	if !ok {
		e.t.Fatalf("no one is to act in a %T", v.View)
	}
	h, human := seatsOf(e.t, v.View)[seat].(engine.Human)
	if !human {
		c, after := e.aiMoveFrom(id, viewer, v.Version)
		if len(c.Events) == 0 {
			e.t.Fatalf("no AI move was made though seat %d, an AI's, is to act", seat)
		}
		return c, after
	}
	own := v.View
	if h.Player != viewer {
		own = e.view(id, h.Player).View
	}
	if mine, seated := viewerOf(own).Seat(); !seated || mine != seat {
		e.t.Fatalf("player %d holds seat %d, to act, but their view places them at %d (seated %v)", h.Player, seat, mine, seated)
	}
	return e.moveFrom(id, h.Player, v.Version, legalMove(e.t, own), viewer)
}

// moveFrom makes player's move at version, which the caller already knows, and
// returns the change and viewer's view after it.
func (e *env) moveFrom(id storage.GameID, player engine.PlayerID, version int64, action engine.Action, viewer engine.PlayerID) (gameservice.Change, gameservice.Viewed) {
	e.t.Helper()
	c, err := e.svc.Move(e.t.Context(), id, player, version, action, time.Now())
	if err != nil {
		e.t.Fatalf("player %d: %+v refused: %v", player, action, err)
	}
	return c, e.checkStep(id, viewer, version, c)
}

// attemptAIMove makes the three steps of an AI's move: read, choose and store.
// When no AI is to act it stops after the read and returns a change that says
// nothing happened.
func attemptAIMove(ctx context.Context, svc *gameservice.Service, id storage.GameID, at time.Time) (gameservice.Change, error) {
	turn, err := svc.ReadAITurn(ctx, id)
	if err != nil {
		return gameservice.Change{}, err
	}
	if !turn.Due {
		return gameservice.Change{Version: turn.Game.Version}, nil
	}
	move, err := svc.ChooseAIMove(turn)
	if err != nil {
		return gameservice.Change{}, err
	}
	return svc.StoreAIMove(ctx, move, at)
}

// aiMoveFrom attempts an AI's move in a game at version, which the caller
// already knows, and returns the change and viewer's view after it.
func (e *env) aiMoveFrom(id storage.GameID, viewer engine.PlayerID, version int64) (gameservice.Change, gameservice.Viewed) {
	e.t.Helper()
	c, err := attemptAIMove(e.t.Context(), e.svc, id, time.Now())
	if err != nil {
		e.t.Fatalf("an AI move: %v", err)
	}
	return c, e.checkStep(id, viewer, version, c)
}

// started returns a started game of the given number of humans (the first is
// the host) with AI players in the other seats.
func (e *env) started(humans int) (storage.GameID, []engine.PlayerID) {
	e.t.Helper()
	id, host := e.pregame()
	users := []engine.PlayerID{host}
	for len(users) < humans {
		u := e.user()
		e.table(id, u, engine.Join{})
		users = append(users, u)
	}
	for range engine.Seats - humans {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	for _, u := range users {
		e.table(id, u, engine.SetReady{Ready: true})
	}
	e.table(id, host, engine.StartGame{})
	return id, users
}

// copyOf stores a copy of the fixture game with the host and seats game id
// has now: finished for round zero, else at the start of that round's
// bidding. It returns the copy's id.
func (e *env) copyOf(id storage.GameID, round int) storage.GameID {
	e.t.Helper()
	var g storage.Game
	err := pgx.BeginTxFunc(e.t.Context(), e.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var err error
		g, err = storage.Load(e.t.Context(), tx, id)
		return err
	})
	if err != nil {
		e.t.Fatalf("loading game %d to copy its seats: %v", id, err)
	}
	c := storagetest.Copy{Name: g.Name, Round: round}
	switch s := g.State.(type) {
	case engine.Bidding:
		c.Host, c.Seats = s.Host, s.Seats
	case engine.TrumpSelection:
		c.Host, c.Seats = s.Host, s.Seats
	case engine.Playing:
		c.Host, c.Seats = s.Host, s.Seats
	case engine.Pregame, engine.Finished:
		e.t.Fatalf("game %d is in a %T; copy the seats of a game in play", id, g.State)
	}
	now := time.Now()
	c.Created, c.Started, c.Ended = now, now, now
	return storagetest.CopyFinished(e.t, e.pool, c).ID
}

// move makes a move at the game's current version.
func (e *env) move(id storage.GameID, player engine.PlayerID, action engine.Action) gameservice.Change {
	e.t.Helper()
	c, _ := e.moveFrom(id, player, e.view(id, player).Version, action, player)
	return c
}

func (e *env) aiMove(id storage.GameID, viewer engine.PlayerID) gameservice.Change {
	e.t.Helper()
	c, _ := e.aiMoveFrom(id, viewer, e.view(id, viewer).Version)
	return c
}

// advanceToHuman makes AI moves until the human's seat is to act.
func (e *env) advanceToHuman(id storage.GameID, human engine.PlayerID) gameservice.Viewed {
	e.t.Helper()
	for range 20 {
		v := e.view(id, human)
		if seat, ok := toAct(v.View); ok {
			if mine, seated := viewerOf(v.View).Seat(); seated && mine == seat {
				return v
			}
		}
		e.aiMove(id, human)
	}
	e.t.Fatalf("the human was not to act after 20 AI moves")
	return gameservice.Viewed{}
}

func toAct(v engine.View) (engine.Seat, bool) {
	switch v := v.(type) {
	case engine.BiddingView:
		return v.ToAct, true
	case engine.TrumpSelectionView:
		return v.ToAct, true
	case engine.PlayingView:
		return v.ToAct, true
	case engine.PregameView, engine.FinishedView:
	}
	return 0, false
}

func viewerOf(v engine.View) engine.Viewer {
	switch v := v.(type) {
	case engine.PregameView:
		return v.Viewer
	case engine.BiddingView:
		return v.Viewer
	case engine.TrumpSelectionView:
		return v.Viewer
	case engine.PlayingView:
		return v.Viewer
	case engine.FinishedView:
		return v.Viewer
	}
	return engine.Spectator()
}

func seatsOf(t *testing.T, v engine.View) [engine.Seats]engine.Occupant {
	t.Helper()
	switch v := v.(type) {
	case engine.PregameView:
		return v.Seats
	case engine.BiddingView:
		return v.Seats
	case engine.TrumpSelectionView:
		return v.Seats
	case engine.PlayingView:
		return v.Seats
	case engine.FinishedView:
		return v.Seats
	}
	t.Fatalf("no seats in view %T", v)
	return [engine.Seats]engine.Occupant{}
}

// withoutVersions returns the seats with each AI seat's version cleared.
func withoutVersions(seats [engine.Seats]engine.Occupant) [engine.Seats]engine.Occupant {
	for i, occupant := range seats {
		if a, ok := occupant.(engine.AI); ok {
			a.Version = engine.AIVersion{}
			seats[i] = a
		}
	}
	return seats
}

// roundsCompleted returns the number of rounds a view shows as completed.
func roundsCompleted(v engine.View) int {
	switch v := v.(type) {
	case engine.BiddingView:
		return len(v.Completed)
	case engine.TrumpSelectionView:
		return len(v.Completed)
	case engine.PlayingView:
		return len(v.Completed)
	case engine.FinishedView:
		return len(v.Completed)
	case engine.PregameView:
	}
	return 0
}

func handOf(v engine.View) []engine.Card {
	switch v := v.(type) {
	case engine.BiddingView:
		return v.Hand
	case engine.TrumpSelectionView:
		return v.Hand
	case engine.PlayingView:
		return v.Hand
	case engine.PregameView, engine.FinishedView:
	}
	return nil
}

// legalMove returns a move the view offers its viewer, taken from the view's
// own options.
func legalMove(t *testing.T, v engine.View) engine.Action {
	t.Helper()
	switch v := v.(type) {
	case engine.BiddingView:
		if slices.ContainsFunc(v.Options, func(o engine.BidOption) bool { return o.Reason == 0 }) {
			return engine.Bid{Tricks: firstAllowed{}.Bid(v, nil)}
		}
	case engine.TrumpSelectionView:
		if len(v.Choices) > 0 {
			return engine.ChooseTrump{Trump: firstAllowed{}.ChooseTrump(v, nil)}
		}
	case engine.PlayingView:
		if len(v.Playable) > 0 {
			return engine.PlayCard{Card: firstAllowed{}.PlayCard(v, nil)}
		}
	case engine.PregameView, engine.FinishedView:
	}
	t.Fatalf("the view %T offers no move", v)
	return nil
}

// firstAllowed is an AI player that makes the first move its view allows, the
// rule legalMove follows for people. Its play is known in advance, which
// TestAIDueFollowsTheSeatToActThroughAGame relies on. It assumes its view
// offers a move, as the engine's does for the seat to act.
type firstAllowed struct{}

func (firstAllowed) Bid(v engine.BiddingView, _ *mathrand.Rand) int {
	for _, o := range v.Options {
		if o.Reason == 0 {
			return o.Tricks
		}
	}
	panic("the bidding view allows no bid")
}

func (firstAllowed) ChooseTrump(v engine.TrumpSelectionView, _ *mathrand.Rand) engine.Trump {
	return v.Choices[0]
}

func (firstAllowed) PlayCard(v engine.PlayingView, _ *mathrand.Rand) engine.Card {
	return v.Playable[0]
}

func sameGame(t *testing.T, got, want gameservice.Viewed) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the game changed:\n%+v\nwas\n%+v", got, want)
	}
}

// together runs f(0) to f(n-1) in goroutines that are released at once, and
// returns what each returned.
func together[T any](n int, f func(i int) T) []T {
	out := make([]T, n)
	ready := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			out[i] = f(i)
		}()
	}
	close(ready)
	wg.Wait()
	return out
}

// copyWith stores a copy of the fixture game, finished for round zero, else at
// the start of that round's bidding. The humans take the first seats in order,
// the first hosting, and the default AI takes the others.
func (e *env) copyWith(round int, humans ...engine.PlayerID) storage.GameID {
	e.t.Helper()
	now := time.Now()
	c := storagetest.Copy{Name: "table", Host: humans[0], Created: now, Started: now, Ended: now, Round: round}
	for seat := range c.Seats {
		if seat < len(humans) {
			c.Seats[seat] = engine.Human{Player: humans[seat], Joined: seat + 1}
		} else {
			player := ai.Default()
			player.Name = "HAL"
			c.Seats[seat] = player
		}
	}
	return storagetest.CopyFinished(e.t, e.pool, c).ID
}
