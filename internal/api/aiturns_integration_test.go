//go:build integration

package api_test

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"log/slog"
)

// ---- the environment ----

// aiRecorder is a notifier that counts every announcement and passes it on to
// the real one, so that streams still wake.
type aiRecorder struct {
	inner  *notify.Postgres
	signal chan struct{}

	mu sync.Mutex
	n  int
}

func (r *aiRecorder) GameChanged(ctx context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error {
	r.mu.Lock()
	r.n++
	r.mu.Unlock()
	select {
	case r.signal <- struct{}{}:
	default:
	}
	return r.inner.GameChanged(ctx, id, waited, lobby)
}

func (r *aiRecorder) UserChanged(ctx context.Context, id engine.PlayerID, lobby bool) error {
	return r.inner.UserChanged(ctx, id, lobby)
}

func (r *aiRecorder) WatchGame(id storage.GameID) (<-chan struct{}, func()) {
	return r.inner.WatchGame(id)
}

func (r *aiRecorder) WatchUser(id engine.PlayerID) (<-chan struct{}, func()) {
	return r.inner.WatchUser(id)
}

func (r *aiRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

// waitFor returns once at least n announcements have been made.
func (r *aiRecorder) waitFor(t *testing.T, n int) {
	t.Helper()
	for r.count() < n {
		select {
		case <-r.signal:
		case <-t.Context().Done():
			t.Fatalf("the test ended with %d announcements, waiting for %d", r.count(), n)
		}
	}
}

// aiEnv serves the API over a real game service and a real notifier that
// listens. Its runner, when it has one, is the real one.
type aiEnv struct {
	*gameEnv
	svc  *gameservice.Service
	rec  *aiRecorder
	logs *sink
	// runLogs is what the runners log.
	runLogs *sink
}

// newAIEnv builds the environment. With live false its server hands no game
// to an AI runner, so that a game is left where it stands.
func newAIEnv(t *testing.T, live bool) *aiEnv {
	t.Helper()
	acc := newAccounts(t, nil)
	n := notify.New(acc.pool, discard())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		n.Listen(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	e := &aiEnv{
		svc:     gameservice.New(acc.pool, discard(), nil),
		rec:     &aiRecorder{inner: n, signal: make(chan struct{}, 1)},
		logs:    &sink{},
		runLogs: &sink{},
	}
	e.gameEnv = &gameEnv{t: t, acc: acc, logs: e.logs}
	var turns api.AITurns = noAITurns{}
	if live {
		turns = e.newRunner()
	}
	e.client, e.base = e.serve(turns)
	return e
}

// newRunner makes a runner over the real game service, stopped when the test
// ends. It is made before the servers that use it, so that it is stopped after
// they are.
func (e *aiEnv) newRunner() *aiturns.Runner {
	e.t.Helper()
	return e.runnerOver(e.svc)
}

func (e *aiEnv) runnerOver(games aiturns.Games) *aiturns.Runner {
	e.t.Helper()
	r := aiturns.New(games, e.rec, aiturns.Limits{Database: 2, Choosing: 2}, slogTo(e.runLogs))
	e.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := r.Stop(ctx); err != nil {
			e.t.Errorf("stopping the runner: %v", err)
		}
	})
	return r
}

// serve starts another server over the database, handing games to turns.
func (e *aiEnv) serve(turns api.AITurns) (nommiev1connect.GameServiceClient, string) {
	e.t.Helper()
	h := api.NewHandler(api.Config{
		Log:         slogTo(e.logs),
		Auth:        e.acc.svc,
		Accounts:    account.New(e.acc.pool),
		Games:       e.svc,
		Notifier:    e.rec,
		AITurns:     turns,
		Streams:     uncheckedStreams(),
		StreamReads: liveness.NewPermits(6),
		Limits:      api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	})
	srv := start(e.t, h)
	base := srv.URL + api.Prefix
	return nommiev1connect.NewGameServiceClient(srv.Client(), base, compatible()), base
}

// requireNoRunnerTrouble requires that no runner logged a warning or an error.
func (e *aiEnv) requireNoRunnerTrouble() {
	e.t.Helper()
	for _, l := range e.runLogs.all() {
		if l.level >= slog.LevelWarn {
			e.t.Errorf("a runner logged %v: %s", l.level, l.text())
		}
	}
}

// ---- a table of one person against three AI players ----

type aiTable struct {
	e     *aiEnv
	human *gamer
	id    int64
	// seat is the human's seat: the host sits in the first.
	seat nommiev1.Seat
	tb   *gameTable
	// w is the human's open stream; nil where none was asked for.
	w *watcher
}

// pregameOfOne makes an unstarted game with one person and three AI players,
// all ready.
func (e *aiEnv) pregameOfOne(watch bool) *aiTable {
	e.t.Helper()
	human := e.person("Hana")
	id, _ := human.create("table")
	for range 3 {
		gok(human, e.client.AddAI, &nommiev1.AddAIRequest{
			GameId:      id,
			Version:     human.current(id),
			Personality: pRandom,
			Difficulty:  nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM,
		})
	}
	gok(human, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: human.current(id), Ready: true})
	a := &aiTable{
		e: e, human: human, id: id, seat: nommiev1.Seat_SEAT_1,
		tb: &gameTable{g: e.gameEnv, id: id},
	}
	if watch {
		a.w = e.watch(human, id, 0)
		a.w.nextSnapshot()
	}
	return a
}

// begin starts the game and returns the version the call answered with.
func (a *aiTable) begin() (seen, answered int64) {
	a.e.t.Helper()
	seen = a.human.current(a.id)
	answered, err := gver(a.human, a.e.client.StartGame, &nommiev1.StartGameRequest{GameId: a.id, Version: seen})
	if err != nil {
		a.e.t.Fatalf("StartGame: %v", err)
	}
	return seen, answered
}

// awaitTurn returns the first snapshot of at least minVersion in which the
// human is to act, or the game is over.
func (a *aiTable) awaitTurn(minVersion int64) *nommiev1.GameSnapshot {
	a.e.t.Helper()
	for {
		s := a.w.nextSnapshot()
		if s.GetVersion() < minVersion {
			continue
		}
		if s.GetFinished() != nil {
			return s
		}
		if r := roundOf(s); r != nil && r.GetToAct() == a.seat {
			return s
		}
	}
}

// settled checks what must hold once the human is to act again after an
// action that was answered with version answered, and the announcements
// counted from before: each AI move was one version and one announcement, the
// human's own change one more announcement, and the game is where the stream
// says it is.
func (a *aiTable) settled(what string, before int, answered int64) *nommiev1.GameSnapshot {
	a.e.t.Helper()
	s := a.awaitTurn(answered)
	want := before + 1 + int(s.GetVersion()-answered)
	a.e.rec.waitFor(a.e.t, want)
	if got := a.e.rec.count(); got != want {
		a.e.t.Fatalf("%s: %d announcements, want %d: the human's change and one for each of the %d AI moves",
			what, got-before, want-before, s.GetVersion()-answered)
	}
	if now := a.human.game(a.id); now.GetVersion() != s.GetVersion() {
		a.e.t.Fatalf("%s: the game is at version %d where the human was to act at %d", what, now.GetVersion(), s.GetVersion())
	}
	return s
}

// start starts the game and waits for the human's turn, checking what follows.
func (a *aiTable) start() *nommiev1.GameSnapshot {
	a.e.t.Helper()
	before := a.e.rec.count()
	seen, answered := a.begin()
	if answered != seen+1 {
		a.e.t.Fatalf("StartGame answered version %d, want its own change, %d", answered, seen+1)
	}
	return a.settled("the start", before, answered)
}

// step makes the human's move from snap and waits for the human's turn again.
func (a *aiTable) step(snap *nommiev1.GameSnapshot, n int) *nommiev1.GameSnapshot {
	a.e.t.Helper()
	before := a.e.rec.count()
	picked := a.tb.move(a.human, snap, n)
	if picked.version != snap.GetVersion()+1 {
		a.e.t.Fatalf("the move was answered with version %d, want the version of its own change, %d",
			picked.version, snap.GetVersion()+1)
	}
	return a.settled("a human move", before, picked.version)
}

// play makes up to limit human moves, or until the game is over.
func (a *aiTable) play(snap *nommiev1.GameSnapshot, limit int) (*nommiev1.GameSnapshot, int) {
	a.e.t.Helper()
	moves := 0
	for ; moves < limit && snap.GetFinished() == nil; moves++ {
		snap = a.step(snap, moves*5+1)
	}
	return snap, moves
}

// leaveAtAnAIsTurn starts the game on a server that plays no AI move, and
// advances it by the human's moves until an AI is to act.
func (a *aiTable) leaveAtAnAIsTurn() *nommiev1.GameSnapshot {
	a.e.t.Helper()
	a.begin()
	for i := range 200 {
		snap := a.human.game(a.id)
		if snap.GetFinished() != nil {
			a.e.t.Fatal("the game finished before an AI was left to act")
		}
		if roundOf(snap).GetToAct() != a.seat {
			return snap
		}
		a.tb.move(a.human, snap, i)
	}
	a.e.t.Fatal("no AI was left to act in 200 human moves")
	return nil
}

// ---- play goes on after each human action ----

// After the start and after each action of the human, the AI players move one
// after another until the human is to act again: each move one version and
// one announcement, and each action answered with its own version.
func TestAIPlayersMoveOnAfterEachHumanAction(t *testing.T) {
	t.Parallel()
	e := newAIEnv(t, true)
	a := e.pregameOfOne(true)
	snap := a.start()
	snap, moves := a.play(snap, 40)
	if moves == 0 && snap.GetFinished() == nil {
		t.Fatal("no move was made")
	}
	e.requireNoRunnerTrouble()
}

// A person can play a game against three AI players alone, to its finish.
// The rounds before the last are a copy of the fixture game: the whole-game
// test plays them all through the API, and what this test adds is the AI
// players and the runner carrying the game through its last round to the
// finish.
func TestAHumanAloneCanPlayTheLastRoundWithThreeAIPlayersToTheFinish(t *testing.T) {
	t.Parallel()
	e := newAIEnv(t, true)
	human := e.person("Hana")
	version, ok := ai.Version(ai.Random)
	if !ok {
		t.Fatalf("no version of the %s personality", ai.Random)
	}
	at := time.Now()
	c := storagetest.Copy{Name: "table", Host: engine.PlayerID(human.id), Created: at, Started: at, Round: engine.Rounds}
	c.Seats[0] = engine.Human{Player: engine.PlayerID(human.id), Joined: 1}
	for i := 1; i < engine.Seats; i++ {
		c.Seats[i] = engine.AI{Personality: ai.Random, Difficulty: ai.Medium, Version: version, Name: "HAL"}
	}
	id := int64(storagetest.CopyFinished(t, e.acc.pool, c).ID)
	// With one person at the table, the game waits on someone only when it is
	// that person's turn, so no AI move is left for the runner to find.
	storagetest.Advance(t, e.acc.pool, storage.GameID(id), at, func(s engine.State) bool {
		return storagetest.RoundBegun(engine.Rounds)(s) && len(engine.WaitingOn(s)) > 0
	})
	a := &aiTable{e: e, human: human, id: id, seat: nommiev1.Seat_SEAT_1, tb: &gameTable{g: e.gameEnv, id: id}}
	a.w = e.watch(human, id, 0)
	a.w.nextSnapshot()
	snap, _ := a.play(human.game(id), 500)
	fin := snap.GetFinished()
	if fin == nil {
		t.Fatalf("the game ended in phase %v, want finished", phaseOf(snap))
	}
	if n := len(fin.GetGame().GetCompleted()); n != 26 {
		t.Errorf("%d rounds completed, want 26", n)
	}
	e.requireNoRunnerTrouble()
}

// ---- a game left at an AI's turn ----

// A server that stops between a change and the AI move that should follow
// leaves the game where it is; the next to start has Recover play it on.
func TestRecoverMovesAGameLeftAtAnAIsTurn(t *testing.T) {
	t.Parallel()
	e := newAIEnv(t, false)
	a := e.pregameOfOne(false)

	// Games Recover must leave alone: an unstarted game with an AI player, and
	// a started game of four people.
	pregame := e.person("Lia")
	pregameID, _ := pregame.create("pregame")
	gok(pregame, e.client.AddAI, &nommiev1.AddAIRequest{
		GameId:      pregameID,
		Version:     pregame.current(pregameID),
		Personality: pRandom,
		Difficulty:  nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM,
	})
	people := e.startedTable("Ann", "Ben", "Cat", "Don")
	pregameBefore, peopleBefore := pregame.game(pregameID), people.seats[0].game(people.id)

	stuck := a.leaveAtAnAIsTurn()
	before := e.rec.count()

	e.newRunner().Recover(t.Context())

	now := a.human.game(a.id)
	if now.GetFinished() == nil && roundOf(now).GetToAct() != a.seat {
		t.Fatalf("an AI is still to act, at version %d", now.GetVersion())
	}
	if now.GetVersion() <= stuck.GetVersion() {
		t.Fatalf("the game is at version %d, where Recover found it at %d", now.GetVersion(), stuck.GetVersion())
	}
	if got, want := e.rec.count()-before, int(now.GetVersion()-stuck.GetVersion()); got != want {
		t.Errorf("%d announcements for %d AI moves", got, want)
	}
	pregame.unchanged(pregameID, pregameBefore)
	people.seats[0].unchanged(people.id, peopleBefore)
	e.requireNoRunnerTrouble()
}

// A person opening the game is what sets it going when no server start did.
func TestOpeningAStreamMovesAGameLeftAtAnAIsTurn(t *testing.T) {
	t.Parallel()
	e := newAIEnv(t, false)
	a := e.pregameOfOne(false)
	stuck := a.leaveAtAnAIsTurn()
	before := e.rec.count()

	runner := e.newRunner()
	client, base := e.serve(runner)
	second := &gameEnv{t: t, acc: e.acc, base: base, client: client, logs: &sink{}}
	a.w = second.watch(a.human.through(second), a.id, 0)

	now := a.awaitTurn(stuck.GetVersion() + 1)
	if now.GetVersion() <= stuck.GetVersion() {
		t.Fatalf("the game is at version %d, where the stream found it at %d", now.GetVersion(), stuck.GetVersion())
	}
	want := before + int(now.GetVersion()-stuck.GetVersion())
	e.rec.waitFor(t, want)
	if got := e.rec.count(); got != want {
		t.Errorf("%d announcements for %d AI moves", got-before, want-before)
	}
	e.requireNoRunnerTrouble()
}

// ---- an outage ----

// flakyGames makes its first uses of the database through a service whose
// database refuses every connection, which fails as a real outage does, and
// the rest through the real one.
type flakyGames struct {
	real, dead *gameservice.Service
	remaining  atomic.Int64
	refused    atomic.Int64
}

func (f *flakyGames) down() bool {
	if f.remaining.Add(-1) >= 0 {
		f.refused.Add(1)
		return true
	}
	return false
}

func (f *flakyGames) ReadAITurn(ctx context.Context, id storage.GameID) (gameservice.AITurn, error) {
	if f.down() {
		return f.dead.ReadAITurn(ctx, id)
	}
	return f.real.ReadAITurn(ctx, id)
}

func (f *flakyGames) ChooseAIMove(turn gameservice.AITurn) (gameservice.AIMove, error) {
	return f.real.ChooseAIMove(turn)
}

func (f *flakyGames) StoreAIMove(ctx context.Context, move gameservice.AIMove, at time.Time) (gameservice.Change, error) {
	if f.down() {
		return f.dead.StoreAIMove(ctx, move, at)
	}
	return f.real.StoreAIMove(ctx, move, at)
}

func (f *flakyGames) StartedWithAI(ctx context.Context) ([]storage.GameID, error) {
	if f.down() {
		return f.dead.StartedWithAI(ctx)
	}
	return f.real.StartedWithAI(ctx)
}

// A database that cannot be reached for the first few attempts only delays the
// moves: they are made once it can be.
func TestAnAIMoveIsRetriedAfterAnOutage(t *testing.T) {
	t.Parallel()
	e := newAIEnv(t, false)
	a := e.pregameOfOne(true)
	stuck := a.leaveAtAnAIsTurn()

	// A pool whose address is of a listener that has closed: every connection
	// is refused.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "postgres://nobody@" + ln.Addr().String() + "/nothing"
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	deadPool, err := pgxpool.New(t.Context(), gone)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(deadPool.Close)

	const outage = 1
	flaky := &flakyGames{real: e.svc, dead: gameservice.New(deadPool, discard(), nil)}
	flaky.remaining.Store(outage)
	before := e.rec.count()

	e.runnerOver(flaky).Play(t.Context(), storage.GameID(a.id))

	now := a.awaitTurn(stuck.GetVersion() + 1)
	if got := flaky.refused.Load(); got != outage {
		t.Errorf("%d attempts met the outage, want %d", got, outage)
	}
	want := before + int(now.GetVersion()-stuck.GetVersion())
	e.rec.waitFor(t, want)
	if got := e.rec.count(); got != want {
		t.Errorf("%d announcements for %d AI moves", got-before, want-before)
	}

	var warnings int
	for _, l := range e.runLogs.all() {
		switch {
		case l.level == slog.LevelWarn:
			warnings++
		case l.level > slog.LevelWarn:
			t.Errorf("the outage was logged as a fault: %s", l.text())
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings logged for an outage of %d attempts, want 1", warnings, outage)
	}
}
