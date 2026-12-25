package lobbystream_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/storage"
)

// Every test runs inside a synctest bubble, so the seconds the hub waits pass
// at once and nothing waits on real time.

const (
	// The intervals of docs/live-updates.md, written out here and not taken
	// from the package.
	gap       = time.Second
	silence   = 10 * time.Second
	readLimit = 3 * time.Second
	justUnder = time.Millisecond
)

// ---- games ----

func human(id engine.PlayerID) engine.Human { return engine.Human{Player: id, Joined: int(id)} }

func ai() engine.AI { return engine.AI{Personality: "random", Difficulty: "strong"} }

func standIn(id engine.PlayerID) engine.AI {
	return engine.AI{Personality: "random", Difficulty: "strong", Original: human(id)}
}

// game is a listed game whose host is the first human in its seats, and
// whose people are named after their ids.
func game(id storage.GameID, started bool, seats ...engine.Occupant) storage.ListedGame {
	g := storage.ListedGame{ID: id, Name: fmt.Sprintf("game %d", id), Started: started, Names: map[engine.PlayerID]string{}}
	copy(g.Seats[:], seats)
	for _, occupant := range g.Seats {
		var player engine.PlayerID
		switch o := occupant.(type) {
		case engine.Human:
			player = o.Player
		case engine.AI:
			player = o.Original.Player
		}
		if player == 0 {
			continue
		}
		g.Names[player] = fmt.Sprintf("player %d", player)
		if g.Host == 0 {
			g.Host = player
		}
	}
	return g
}

// ---- fakes ----

type fakeGames struct {
	mu    sync.Mutex
	games []storage.ListedGame
	err   error
	reads []time.Time
	// onRead runs before a read, with its number from 1. An error it returns
	// is the read's. It may block.
	onRead func(ctx context.Context, n int) error
}

func (g *fakeGames) set(games ...storage.ListedGame) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.games = games
}

func (g *fakeGames) fail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.err = err
}

func (g *fakeGames) readTimes() []time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.reads)
}

func (g *fakeGames) LobbyGames(ctx context.Context) ([]storage.ListedGame, error) {
	g.mu.Lock()
	g.reads = append(g.reads, time.Now())
	n := len(g.reads)
	hook := g.onRead
	g.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n); err != nil {
			return nil, err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return nil, g.err
	}
	return slices.Clone(g.games), nil
}

type fakeNotifier struct {
	ch chan struct{}
	// panics makes WatchLobby panic, as a fault in the hub's own run.
	panics bool
}

func (n *fakeNotifier) WatchLobby() (<-chan struct{}, func()) {
	if n.panics {
		panic("the notifier failed")
	}
	return n.ch, func() {}
}

// announce leaves a wake-up, as the real notifier does: one is held at most.
func (n *fakeNotifier) announce() {
	select {
	case n.ch <- struct{}{}:
	default:
	}
}

// message is what a sink was sent, with each list as its games' ids.
type message struct {
	kind              string // "lists" or "heartbeat"
	mine, join, watch string
	joinOptions       string
	token             string
	at                time.Time
}

type fakeSink struct {
	mu   sync.Mutex
	sent []message
	fail error
}

func (s *fakeSink) record(m message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.sent = append(s.sent, m)
	return nil
}

func optionsText(options ...engine.JoinOption) string {
	text := ""
	for _, o := range options {
		text += fmt.Sprintf("%d ", o)
	}
	return text
}

func ids(entries []lobbystream.Entry) string {
	out := make([]storage.GameID, len(entries))
	for i, e := range entries {
		out[i] = e.Game.ID
	}
	return fmt.Sprint(out)
}

func (s *fakeSink) Lists(lists lobbystream.Lists, token string) error {
	var options []engine.JoinOption
	for _, e := range lists.ToJoin {
		options = append(options, e.Join)
	}
	for _, e := range slices.Concat(lists.Mine, lists.ToWatch) {
		if e.Join != engine.JoinNotOffered {
			return fmt.Errorf("game %d is outside the games to join but has a join option", e.Game.ID)
		}
	}
	return s.record(message{
		kind: "lists", mine: ids(lists.Mine), join: ids(lists.ToJoin), watch: ids(lists.ToWatch),
		joinOptions: optionsText(options...), token: token, at: time.Now(),
	})
}

func (s *fakeSink) Heartbeat(token string) error {
	return s.record(message{kind: "heartbeat", token: token, at: time.Now()})
}

func (s *fakeSink) messages() []message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

func (s *fakeSink) last(t *testing.T) message {
	t.Helper()
	sent := s.messages()
	if len(sent) == 0 {
		t.Fatal("the stream sent nothing")
	}
	return sent[len(sent)-1]
}

// ---- harness ----

type env struct {
	t        *testing.T
	games    *fakeGames
	notifier *fakeNotifier
	stopping chan struct{}
	hub      *lobbystream.Hub
	cancel   context.CancelFunc
	ran      chan struct{}
}

// newEnv runs a hub until the test ends.
func newEnv(t *testing.T, games ...storage.ListedGame) *env {
	t.Helper()
	return newEnvWith(t, &fakeNotifier{ch: make(chan struct{}, 1)}, games...)
}

func newEnvWith(t *testing.T, notifier *fakeNotifier, games ...storage.ListedGame) *env {
	t.Helper()
	e := &env{
		t:        t,
		games:    &fakeGames{games: games},
		notifier: notifier,
		stopping: make(chan struct{}),
		ran:      make(chan struct{}),
	}
	e.hub = lobbystream.New(e.games, e.notifier, liveness.NewPermits(1), e.stopping, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var ctx context.Context
	ctx, e.cancel = context.WithCancel(context.Background())
	go func() {
		defer close(e.ran)
		e.hub.Run(ctx)
	}()
	t.Cleanup(func() {
		e.cancel()
		<-e.ran
	})
	synctest.Wait()
	return e
}

// stream is one stream run in a goroutine of the bubble.
type stream struct {
	t      *testing.T
	sink   *fakeSink
	cancel context.CancelFunc
	done   chan error
}

func (e *env) open(player engine.PlayerID, lastToken string) *stream {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &stream{t: e.t, sink: &fakeSink{}, cancel: cancel, done: make(chan error, 1)}
	go func() { s.done <- e.hub.Stream(ctx, player, lastToken, s.sink) }()
	e.t.Cleanup(func() {
		cancel()
		// Put back, so that a later look at it finds it.
		err := <-s.done
		s.done <- err
	})
	synctest.Wait()
	return s
}

// ended returns the stream's error, failing if it is still open.
func (s *stream) ended() error {
	s.t.Helper()
	select {
	case err := <-s.done:
		s.done <- err
		return err
	default:
	}
	s.t.Fatal("the stream is still open")
	return nil
}

func (s *stream) requireOpen() {
	s.t.Helper()
	select {
	case err := <-s.done:
		s.done <- err
		s.t.Fatalf("the stream ended, with %v", err)
	default:
	}
}

func (s *stream) close() {
	s.t.Helper()
	s.cancel()
	synctest.Wait()
}

func wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func requireReads(t *testing.T, g *fakeGames, want int) {
	t.Helper()
	if got := len(g.readTimes()); got != want {
		t.Fatalf("the games were read %d times, want %d", got, want)
	}
}

// ---- opening ----

// A stream opens with the lists divided for its person: the games they hold
// a seat in, the unstarted games they may join and how, and the games in
// progress to watch. A full unstarted game of others is in none.
func TestAStreamOpensWithTheListsDividedForItsPerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const me = 1
		e := newEnv(t,
			game(9, true, human(2), ai(), ai(), ai()),              // to watch
			game(8, true, standIn(me), human(2), ai(), ai()),       // mine: left, may take back
			game(7, false, human(2), human(3), human(4), human(5)), // full: none
			game(6, false, human(2), ai(), human(3), human(4)),     // to join: an AI's seat
			game(5, false, human(2)),                               // to join: a free seat
			game(4, false, human(2), human(me)),                    // mine: seated
			game(3, true, human(me), ai(), ai(), ai()),             // mine: playing
		)
		s := e.open(me, "")
		sent := s.sink.messages()
		if len(sent) != 1 {
			t.Fatalf("the stream opened with %v, want one message", sent)
		}
		got := sent[0]
		want := message{
			kind: "lists", mine: "[8 4 3]", join: "[6 5]", watch: "[9]",
			joinOptions: optionsText(engine.JoinAISeat, engine.JoinFreeSeat),
		}
		got.token, got.at = "", time.Time{}
		if got != want {
			t.Errorf("the stream opened with\n%+v\nwant\n%+v", got, want)
		}
		if sent[0].token == "" {
			t.Error("the lists' token is empty")
		}
		requireReads(t, e.games, 1)
	})
}

// With no game at all, someone who holds nothing is still sent the lists,
// each empty, with a token.
func TestAStreamOpensWithEmptyListsForSomeoneWhoHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t)
		s := e.open(1, "")
		got := s.sink.last(t)
		if got.kind != "lists" || got.mine != "[]" || got.join != "[]" || got.watch != "[]" || got.token == "" {
			t.Errorf("the stream opened with %+v, want three empty lists and a token", got)
		}
	})
}

// A stream opened with the token of the lists as they stand opens with a
// heartbeat carrying it, and sends no lists.
func TestAStreamOpenedWithTheCurrentTokenOpensWithAHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		first := e.open(1, "")
		token := first.sink.last(t).token

		again := e.open(1, token)
		if sent := again.sink.messages(); len(sent) != 1 || sent[0].kind != "heartbeat" || sent[0].token != token {
			t.Errorf("a stream opened with the current token sent %+v, want one heartbeat with it", sent)
		}

		stale := e.open(1, "stale")
		if got := stale.sink.last(t); got.kind != "lists" || got.token != token {
			t.Errorf("a stream opened with another token sent %+v, want the lists", got)
		}
	})
}

// A token names the lists a person is shown: two people shown the same
// lists hold the same token, and different lists have different tokens.
func TestATokenNamesTheListsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		one := e.open(1, "")
		token := one.sink.last(t).token

		same := e.open(3, token)
		if got := same.sink.last(t); got.kind != "heartbeat" || got.token != token {
			t.Errorf("someone shown the same lists, holding their token, was sent %+v, want a heartbeat", got)
		}
		host := e.open(2, token)
		if got := host.sink.last(t); got.kind != "lists" || got.token == token || got.mine != "[5]" {
			t.Errorf("the host, holding another's token, was sent %+v, want their own lists", got)
		}
	})
}

// A change to a game the person is not shown sends them nothing: a full
// unstarted game of others is in none of their lists.
func TestAChangeThePersonIsNotShownSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		full := game(7, false, human(2), human(3), human(4), human(5))
		e := newEnv(t, full, game(5, false, human(2)))
		s := e.open(1, "")
		count := len(s.sink.messages())

		renamed := full
		renamed.Names = map[engine.PlayerID]string{2: "someone else", 3: "c", 4: "d", 5: "e"}
		e.games.set(renamed, game(5, false, human(2)))
		e.notifier.announce()
		wait(gap)
		e.games.set(game(5, false, human(2)))
		e.notifier.announce()
		wait(gap)
		requireReads(t, e.games, 3)
		if sent := s.sink.messages(); len(sent) != count {
			t.Errorf("changes to a game the person is not shown sent %+v", sent[count:])
		}

		// One they are shown is sent.
		e.games.set(game(6, false, human(2)), game(5, false, human(2)))
		e.notifier.announce()
		wait(gap)
		if got := s.sink.last(t); got.join != "[6 5]" {
			t.Errorf("a new game to join sent %+v", got)
		}
	})
}

// A stream opened while another is open is sent the latest read at once,
// with no read of its own: the hub has heeded every change since it.
func TestAStreamOpensAtOnceFromTheLatestRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		e.open(1, "")
		opened := time.Now()
		second := e.open(3, "")
		if got := second.sink.last(t); got.kind != "lists" || got.join != "[5]" || !got.at.Equal(opened) {
			t.Fatalf("a second stream opened with %+v, want the lists at once", got)
		}
		requireReads(t, e.games, 1)

		// So is one opened a moment after a change, with the change to
		// follow when it is read.
		e.games.set(game(6, false, human(2)), game(5, false, human(2)))
		e.notifier.announce()
		third := e.open(4, "")
		if got := third.sink.last(t); got.join != "[5]" || !got.at.Equal(opened) {
			t.Fatalf("a stream opened before the change was read opened with %+v, want the latest read at once", got)
		}
		wait(gap)
		if got := third.sink.last(t); got.join != "[6 5]" {
			t.Errorf("the change reached the stream as %+v", got)
		}
	})
}

// After a spell with no stream, when the hub heeded no announcement, a
// stream opening is read for at once, however recent the last read.
func TestAStreamOpenedAfterAQuietSpellIsReadForAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		first := e.open(1, "")
		first.close()
		// A change announced while nobody watches is not read.
		e.games.set(game(6, false, human(2)), game(5, false, human(2)))
		e.notifier.announce()
		synctest.Wait()
		requireReads(t, e.games, 1)

		opened := time.Now()
		again := e.open(1, "")
		requireReads(t, e.games, 2)
		if got := again.sink.last(t); got.join != "[6 5]" || !got.at.Equal(opened) {
			t.Errorf("a stream opened after a quiet spell opened with %+v, want the games as changed, at once", got)
		}
	})
}

// A stream opened while the first read after a quiet spell is under way
// takes that read when it is done, with no read of its own; a read under
// way when the spell began is never taken.
func TestAStreamOpenedDuringATrustedReadTakesIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		release := make(chan struct{})
		e.games.onRead = func(_ context.Context, n int) error {
			if n == 1 {
				<-release
			}
			return nil
		}
		first := e.open(1, "")
		second := e.open(3, "")
		requireReads(t, e.games, 1)
		close(release)
		synctest.Wait()
		requireReads(t, e.games, 1)
		for name, s := range map[string]*stream{"the first": first, "the second": second} {
			if got := s.sink.last(t); got.join != "[5]" {
				t.Errorf("%s stream opened with %+v", name, got)
			}
		}
	})
}

// A read under way as the last stream closes may miss a change announced
// while nobody watched, so a stream opened after it is read for afresh.
func TestAReadBegunBeforeAQuietSpellIsNotTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		release := make(chan struct{})
		e.games.onRead = func(_ context.Context, n int) error {
			switch n {
			case 2:
				<-release
			case 3:
				// The change made while nobody watched: only a read after
				// the spell finds it.
				e.games.set(game(6, false, human(2)), game(5, false, human(2)))
			}
			return nil
		}
		first := e.open(1, "")
		e.notifier.announce()
		wait(gap)
		requireReads(t, e.games, 2)
		first.close()
		late := e.open(1, "")
		close(release)
		synctest.Wait()
		requireReads(t, e.games, 3)
		if got := late.sink.last(t); got.join != "[6 5]" {
			t.Errorf("the stream opened with %+v, want the games as changed", got)
		}
		if n := len(late.sink.messages()); n != 1 {
			t.Errorf("the stream sent %d messages, want one", n)
		}
	})
}

// ---- changes ----

// A change announced is read once for every stream, and each is sent its
// lists. A read that finds the person's lists unchanged sends them nothing.
func TestOneReadServesEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		a := e.open(1, "")
		b := e.open(3, "")
		c := e.open(2, "")
		wait(gap)
		before := len(e.games.readTimes())

		e.games.set(game(6, true, human(1), ai(), ai(), ai()), game(5, false, human(2)))
		e.notifier.announce()
		wait(gap)
		requireReads(t, e.games, before+1)
		if got := a.sink.last(t); got.mine != "[6]" {
			t.Errorf("the person seated in the new game was sent %+v", got)
		}
		if got := b.sink.last(t); got.watch != "[6]" {
			t.Errorf("another person was sent %+v, want the new game to watch", got)
		}
		if got := c.sink.last(t); got.watch != "[6]" || got.mine != "[5]" {
			t.Errorf("the host of the other game was sent %+v", got)
		}

		// A change the lists do not show sends nothing.
		count := len(a.sink.messages())
		e.notifier.announce()
		wait(gap)
		if got := len(a.sink.messages()); got != count {
			t.Errorf("a read that found nothing new sent %v", a.sink.messages()[count:])
		}
	})
}

// Reads begin at least a second apart: a burst of changes is one read, and
// no stream is sent more than one update a second.
func TestABurstOfChangesIsReadOnceASecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(1, false, human(2)))
		s := e.open(1, "")

		for i := range 10 {
			e.games.set(game(storage.GameID(10+i), false, human(2)))
			e.notifier.announce()
			wait(gap / 10)
		}
		wait(gap)
		reads := e.games.readTimes()
		for i := 1; i < len(reads); i++ {
			if d := reads[i].Sub(reads[i-1]); d < gap {
				t.Fatalf("reads %d and %d began %v apart, want at least %v", i, i+1, d, gap)
			}
		}
		if len(reads) > 3 {
			t.Errorf("a burst of ten changes in a second took %d reads", len(reads))
		}
		if got := s.sink.last(t); got.join != "[19]" {
			t.Errorf("after the burst the stream holds %+v, want the last change", got)
		}
		sent := s.sink.messages()
		for i := 1; i < len(sent); i++ {
			if d := sent[i].at.Sub(sent[i-1].at); d < gap {
				t.Errorf("messages %d and %d were sent %v apart", i, i+1, d)
			}
		}
	})
}

// ---- silence ----

// While a stream is open the hub reads every ten seconds unasked, which finds
// a change whose announcement was lost; a stream that has sent nothing for
// ten seconds sends a heartbeat with the token it holds.
func TestTheHubFindsAnUnannouncedChangeAndStreamsBeatWhenSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		s := e.open(1, "")
		token := s.sink.last(t).token

		wait(silence - justUnder)
		requireReads(t, e.games, 1)
		if got := len(s.sink.messages()); got != 1 {
			t.Fatalf("the stream sent %d messages before ten seconds of silence", got)
		}
		wait(justUnder)
		requireReads(t, e.games, 2)
		if got := s.sink.last(t); got.kind != "heartbeat" || got.token != token {
			t.Fatalf("after ten seconds of silence the stream sent %+v, want a heartbeat", got)
		}

		// A change nobody announced. The hub's next read and the stream's
		// next heartbeat fall at the same instant, so either may come first.
		e.games.set(game(6, false, human(2)), game(5, false, human(2)))
		wait(silence)
		requireReads(t, e.games, 3)
		var found *message
		for _, m := range s.sink.messages() {
			if m.kind == "lists" && m.join == "[6 5]" {
				found = &m
			}
		}
		if found == nil {
			t.Fatalf("an unannounced change was not sent at the next read: %+v", s.sink.messages())
		}
		// The lists break the silence; the next heartbeat is ten seconds on.
		wait(silence - justUnder)
		if got := s.sink.last(t); !got.at.Equal(found.at) {
			t.Fatalf("the stream sent %+v within ten seconds of the lists", got)
		}
		wait(justUnder)
		if got := s.sink.last(t); got.kind != "heartbeat" {
			t.Fatalf("ten seconds after the lists the stream sent %+v, want a heartbeat", got)
		}
	})
}

// A hub that holds no stream reads nothing, however many changes are
// announced or seconds pass; once the last stream ends it stops reading.
func TestAHubWithNoStreamReadsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		e.notifier.announce()
		wait(time.Minute)
		requireReads(t, e.games, 0)

		s := e.open(1, "")
		requireReads(t, e.games, 1)
		s.close()
		e.notifier.announce()
		wait(time.Minute)
		requireReads(t, e.games, 1)

		e.open(1, "")
		requireReads(t, e.games, 2)
	})
}

// ---- failures ----

// A read that fails ends every stream with its error, as a stream's own
// failed read would. A stream opened later is read for afresh.
func TestAFailedReadEndsEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		a := e.open(1, "")
		b := e.open(3, "")
		unreachable := errors.New("the database is unreachable")
		e.games.fail(unreachable)
		e.notifier.announce()
		wait(gap)
		for name, s := range map[string]*stream{"the first": a, "the second": b} {
			if err := s.ended(); !errors.Is(err, unreachable) {
				t.Errorf("%s stream ended with %v, want the read's error", name, err)
			}
		}

		e.games.fail(nil)
		later := e.open(1, "")
		wait(gap)
		if got := later.sink.last(t); got.kind != "lists" {
			t.Errorf("a stream opened after the failure was sent %+v", got)
		}
	})
}

// A read that runs out of its three seconds ends the streams with
// ErrReadTimeout.
func TestAReadThatTakesTooLongEndsTheStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		s := e.open(1, "")
		e.games.onRead = func(ctx context.Context, n int) error {
			<-ctx.Done()
			return ctx.Err()
		}
		e.notifier.announce()
		wait(gap + readLimit - justUnder)
		s.requireOpen()
		wait(justUnder)
		if err := s.ended(); !errors.Is(err, liveness.ErrReadTimeout) {
			t.Errorf("the stream ended with %v, want ErrReadTimeout", err)
		}
	})
}

// A sink's error ends its own stream and no other.
func TestASinkErrorEndsOnlyItsStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		failing := e.open(1, "")
		kept := e.open(3, "")
		gone := errors.New("the page has gone")
		failing.sink.mu.Lock()
		failing.sink.fail = gone
		failing.sink.mu.Unlock()
		e.games.set(game(6, false, human(2)))
		e.notifier.announce()
		wait(gap)
		if err := failing.ended(); !errors.Is(err, gone) {
			t.Errorf("the stream ended with %v, want the sink's error", err)
		}
		kept.requireOpen()
		if got := kept.sink.last(t); got.join != "[6]" {
			t.Errorf("the other stream was sent %+v", got)
		}
	})
}

// ---- stopping ----

// When the server stops, every open stream ends cleanly, and one opened
// afterwards is refused with ErrStopping.
func TestStoppingEndsEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		a := e.open(1, "")
		b := e.open(3, "")
		close(e.stopping)
		synctest.Wait()
		for name, s := range map[string]*stream{"the first": a, "the second": b} {
			if err := s.ended(); err != nil {
				t.Errorf("%s stream ended with %v, want nil", name, err)
			}
		}
		late := e.open(1, "")
		if err := late.ended(); !errors.Is(err, liveness.ErrStopping) {
			t.Errorf("a stream opened while stopping ended with %v, want ErrStopping", err)
		}
	})
}

// When the server stops and the hub's run ends at the same moment, every
// stream still ends cleanly: the hub's end is part of the stop.
func TestAStreamEndsCleanlyWhenTheHubEndsAsTheServerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		streams := []*stream{e.open(1, ""), e.open(2, ""), e.open(3, "")}
		wait(gap)
		close(e.stopping)
		e.cancel()
		synctest.Wait()
		for i, s := range streams {
			if err := s.ended(); err != nil {
				t.Errorf("stream %d ended with %v, want nil", i+1, err)
			}
		}
	})
}

// A read that panics ends the streams with an error, as a failed read does,
// and the hub goes on: a stream opened afterwards is sent its lists.
func TestAReadThatPanicsFailsOnlyThatRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		s := e.open(1, "")
		e.games.onRead = func(_ context.Context, n int) error {
			if n == 2 {
				panic("a row the read cannot take")
			}
			return nil
		}
		e.notifier.announce()
		wait(gap)
		if err := s.ended(); err == nil || errors.Is(err, liveness.ErrStopping) {
			t.Errorf("the stream ended with %v, want the read's failure", err)
		}
		later := e.open(1, "")
		wait(gap)
		if got := later.sink.last(t); got.kind != "lists" {
			t.Errorf("a stream opened after the panic was sent %+v", got)
		}
	})
}

// A panic in the hub's own run, outside a read, ends the lobby of the
// process: every stream then ends with an error, which is not the clean
// end of a stop. Only a restart of the process brings the lobby back.
func TestAPanicInTheHubEndsEveryStreamWithAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnvWith(t, &fakeNotifier{ch: make(chan struct{}, 1), panics: true}, game(5, false, human(2)))
		s := e.open(1, "")
		if err := s.ended(); err == nil || errors.Is(err, liveness.ErrStopping) {
			t.Errorf("the stream ended with %v, want the hub's failure", err)
		}
	})
}

// When the hub's run ends, every stream ends with ErrStopping, and so does
// one opened afterwards. The server's main relies on this: it ends the hub
// only after the server has begun to stop, so that a stream ends cleanly.
func TestTheHubEndingEndsEveryStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		s := e.open(1, "")
		e.cancel()
		synctest.Wait()
		if err := s.ended(); !errors.Is(err, liveness.ErrStopping) {
			t.Errorf("the stream ended with %v, want ErrStopping", err)
		}
		late := e.open(1, "")
		if err := late.ended(); !errors.Is(err, liveness.ErrStopping) {
			t.Errorf("a stream opened after the hub ended ended with %v, want ErrStopping", err)
		}
	})
}

// A stream whose caller has gone ends with its context's error.
func TestAStreamEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		s := e.open(1, "")
		s.close()
		if err := s.ended(); !errors.Is(err, context.Canceled) {
			t.Errorf("the stream ended with %v, want context.Canceled", err)
		}
	})
}
