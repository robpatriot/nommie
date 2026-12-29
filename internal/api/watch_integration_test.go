//go:build integration

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/openstreams"
)

// ---- the environment of a stream ----

// streamEnv is a gameEnv whose server has a notifier that listens, and that
// can be told to stop. serve adds more servers over the same database, each
// with a notifier and listener of its own, as separate processes would have.
type streamEnv struct {
	*gameEnv
	stopping chan struct{}
	limits   api.Limits
}

func newStreamEnv(t *testing.T) *streamEnv {
	t.Helper()
	return newStreamEnvLimited(t, api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams})
}

func newStreamEnvLimited(t *testing.T, limits api.Limits) *streamEnv {
	t.Helper()
	logs := &sink{}
	s := &streamEnv{
		gameEnv:  &gameEnv{t: t, acc: newAccounts(t, nil), logs: logs},
		stopping: make(chan struct{}),
		limits:   limits,
	}
	s.client, s.base = s.serve(slogTo(logs))
	return s
}

// serve starts another server over the database, with its own notifier and
// its own running listener and lobby hub, and returns its client and
// address.
func (s *streamEnv) serve(log *slog.Logger) (nommiev1connect.GameServiceClient, string) {
	s.t.Helper()
	n := notify.New(s.acc.pool, discard())
	games := gameservice.New(s.acc.pool, discard(), nil)
	reads := liveness.NewPermits(6)
	lobby := lobbystream.New(games, n, reads, s.stopping, discard())
	streams := openstreams.New(s.acc.svc, n, discard())
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { n.Listen(ctx) })
	running.Go(func() { streams.Run(ctx) })
	running.Go(func() { lobby.Run(ctx) })
	s.t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	h := api.NewHandler(api.Config{
		Log:         log,
		Auth:        s.acc.svc,
		Accounts:    account.New(s.acc.pool),
		Admin:       admin.New(s.acc.pool),
		Games:       games,
		Notifier:    n,
		AITurns:     noAITurns{},
		Lobby:       lobby,
		Streams:     streams,
		StreamReads: reads,
		Stopping:    s.stopping,
		Limits:      s.limits,
	})
	srv := start(s.t, h)
	base := srv.URL + api.Prefix
	return nommiev1connect.NewGameServiceClient(srv.Client(), base, compatible()), base
}

// elsewhere returns the same people and games as seen through another server.
func (s *streamEnv) elsewhere() *gameEnv {
	s.t.Helper()
	client, base := s.serve(discard())
	return &gameEnv{t: s.t, acc: s.acc, base: base, client: client, logs: &sink{}}
}

// through returns the person as the other server sees them.
func (p *gamer) through(other *gameEnv) *gamer {
	c := *p
	c.g = other
	return &c
}

// tableThrough returns the table as the other server sees it.
func (tb *gameTable) through(other *gameEnv) *gameTable {
	out := &gameTable{g: other, id: tb.id}
	for i, p := range tb.seats {
		out.seats[i] = p.through(other)
	}
	return out
}

// ---- reading a stream ----

// watcher is an open WatchGame, read by the test one message at a time.
type watcher struct {
	t      *testing.T
	name   string
	msgs   chan *nommiev1.WatchGameResponse
	done   chan struct{}
	cancel context.CancelFunc
	header http.Header
	// err is what the stream ended with; read it once msgs is closed.
	err error
}

func (g *gameEnv) watch(p *gamer, id, last int64) *watcher {
	g.t.Helper()
	return g.watchWith(g.client, p.name, p.token, id, last)
}

// watchWith opens a stream on the client. An empty token sends no session.
func (g *gameEnv) watchWith(client nommiev1connect.GameServiceClient, name, token string, id, last int64) *watcher {
	g.t.Helper()
	ctx, cancel := context.WithCancel(g.t.Context())
	w := &watcher{
		t: g.t, name: name, cancel: cancel,
		msgs: make(chan *nommiev1.WatchGameResponse, 1<<14),
		done: make(chan struct{}),
	}
	req := connect.NewRequest(&nommiev1.WatchGameRequest{GameId: id, LastVersion: last})
	if token != "" {
		req.Header().Set("Cookie", sessionCookie+"="+token)
	}
	go func() {
		defer close(w.done)
		defer close(w.msgs)
		stream, err := client.WatchGame(ctx, req)
		if err != nil {
			w.err = err
			var ce *connect.Error
			if errors.As(err, &ce) {
				w.header = ce.Meta()
			}
			return
		}
		defer func() { _ = stream.Close() }()
		w.header = stream.ResponseHeader()
		for stream.Receive() {
			w.msgs <- stream.Msg()
		}
		w.err = stream.Err()
	}()
	// The server's own shutdown waits for open streams, so each ends first.
	g.t.Cleanup(func() {
		cancel()
		<-w.done
	})
	return w
}

// next returns the next message, and fails the test if the stream has ended.
func (w *watcher) next() *nommiev1.WatchGameResponse {
	w.t.Helper()
	select {
	case m, ok := <-w.msgs:
		if !ok {
			w.t.Fatalf("%s: the stream ended (%v) where a message was due", w.name, w.err)
		}
		return m
	case <-w.t.Context().Done():
		w.t.Fatalf("%s: the test ended while waiting for a message", w.name)
	}
	return nil
}

// nextSnapshot returns the next snapshot, passing over heartbeats.
func (w *watcher) nextSnapshot() *nommiev1.GameSnapshot {
	w.t.Helper()
	for {
		m := w.next()
		switch {
		case m.GetSnapshot() != nil:
			return m.GetSnapshot()
		case m.GetHeartbeat() != nil:
		default:
			w.t.Fatalf("%s: a snapshot was due, got %v", w.name, m)
		}
	}
}

// snapshotAt returns the snapshot of the version, requiring that none skips
// past it, and that every snapshot on the way satisfies check, if given.
func (w *watcher) snapshotAt(version int64, check func(*nommiev1.GameSnapshot)) *nommiev1.GameSnapshot {
	w.t.Helper()
	for {
		s := w.nextSnapshot()
		if check != nil {
			check(s)
		}
		switch {
		case s.GetVersion() == version:
			return s
		case s.GetVersion() > version:
			w.t.Fatalf("%s: version %d arrived where %d was due", w.name, s.GetVersion(), version)
		}
	}
}

// expectEnd requires the stream to end, with no message, and returns the error
// it ended with.
func (w *watcher) expectEnd() error {
	w.t.Helper()
	select {
	case m, ok := <-w.msgs:
		if ok {
			w.t.Fatalf("%s: a message arrived where the end was due: %v", w.name, m)
		}
	case <-w.t.Context().Done():
		w.t.Fatalf("%s: the test ended while waiting for the end", w.name)
	}
	<-w.done
	return w.err
}

// expectDeleted requires the next message to say the game is gone, and the
// stream then to end without an error.
func (w *watcher) expectDeleted() {
	w.t.Helper()
	m := w.next()
	if m.GetDeleted() == nil {
		w.t.Fatalf("%s: a deletion was due, got %v", w.name, m)
	}
	if err := w.expectEnd(); err != nil {
		w.t.Errorf("%s: the stream ended with %v after the deletion, want no error", w.name, err)
	}
}

// failed requires the stream to have ended as the failure says, with no
// message before it.
func (w *watcher) failed(want failure) {
	w.t.Helper()
	err := w.expectEnd()
	if err == nil {
		w.t.Fatalf("%s: the stream ended without an error, want %v", w.name, want.code)
	}
	requireFailure(w.t, err, w.header, want)
}

func requireSnapshot(t *testing.T, who string, got, want *nommiev1.GameSnapshot) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("%s: the stream sent\n%v\nwhere GetGame gives\n%v", who, got, want)
	}
}

var (
	wantUnauthenticated = failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil}
	wantUnavailable     = failure{connect.CodeUnavailable, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, nil}
)

// ---- opening ----

// A stream opens with a snapshot equal to what GetGame returns the same
// caller, in the pregame and in a game being played. A seated player's hand is
// theirs alone, and a spectator is shown none.
func TestAStreamOpensWithTheSnapshotGetGameGives(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	sid := e.person("Sid")

	pregame, people := e.fullPregame("Lia", "Max")
	for _, p := range append(slices.Clone(people), sid) {
		first := e.watch(p, pregame, 0).nextSnapshot()
		requireSnapshot(t, p.name+" in the pregame", first, p.game(pregame))
	}

	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	hands := map[string]string{}
	for _, p := range tb.seats {
		first := e.watch(p, tb.id, 0).nextSnapshot()
		requireSnapshot(t, p.name, first, p.game(tb.id))
		hand := handOf(first)
		if len(hand) == 0 || int32(len(hand)) != roundOf(first).GetHandSize() {
			t.Errorf("%s is sent %d cards, want a whole hand of %d", p.name, len(hand), roundOf(first).GetHandSize())
		}
		for c := range cardSet(hand) {
			if owner, dup := hands[c]; dup {
				t.Errorf("%s is sent %s, which %s was sent too", p.name, c, owner)
			}
			hands[c] = p.name
		}
		if first.GetViewer().GetSeat() == nommiev1.Seat_SEAT_UNSPECIFIED {
			t.Errorf("%s is sent a view with no seat", p.name)
		}
	}
	spectator := e.watch(sid, tb.id, 0).nextSnapshot()
	requireSnapshot(t, "a spectator", spectator, sid.game(tb.id))
	if len(handOf(spectator)) != 0 || offered(spectator) != 0 {
		t.Errorf("a spectator is sent %d cards and %d choices", len(handOf(spectator)), offered(spectator))
	}
}

// A caller who holds the current version is sent a heartbeat of it first, and
// a snapshot when the game changes; one who holds an older version is sent the
// snapshot at once.
func TestAStreamOpensWithAHeartbeatForACallerWhoIsCurrent(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	host, other := people[0], people[1]
	version := host.current(id)

	older := e.watch(host, id, version-1)
	if s := older.nextSnapshot(); s.GetVersion() != version {
		t.Errorf("a caller holding version %d was sent version %d", version-1, s.GetVersion())
	}

	w := e.watch(host, id, version)
	m := w.next()
	if m.GetHeartbeat() == nil || m.GetHeartbeat().GetVersion() != version {
		t.Fatalf("the first message is %v, want a heartbeat of version %d", m, version)
	}
	next := gok(other, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: version, Ready: true}).GetVersion()
	s := w.nextSnapshot()
	if s.GetVersion() != next {
		t.Errorf("the snapshot is of version %d, want %d", s.GetVersion(), next)
	}
	requireSnapshot(t, "the host", s, host.game(id))
}

// ---- changes ----

// A change made by a unary call arrives on every watcher's stream, as a
// snapshot at the new version, each for its own viewer.
func TestAChangeArrivesOnEveryStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	sid := e.person("Sid")

	everyone := append(slices.Clone(tb.seats[:]), sid)
	streams := make([]*watcher, len(everyone))
	version := tb.seats[0].current(tb.id)
	for i, p := range everyone {
		streams[i] = e.watch(p, tb.id, 0)
		if s := streams[i].nextSnapshot(); s.GetVersion() != version {
			t.Fatalf("%s opens at version %d, want %d", p.name, s.GetVersion(), version)
		}
	}

	for range 3 {
		actor, own := tb.toAct(tb.seats[0].game(tb.id))
		moved := tb.move(actor, own, 0)
		if moved.version != own.GetVersion()+1 {
			t.Fatalf("a move moved version %d to %d", own.GetVersion(), moved.version)
		}
		for i, p := range everyone {
			s := streams[i].nextSnapshot()
			if s.GetVersion() != moved.version {
				t.Fatalf("%s is sent version %d, want %d", p.name, s.GetVersion(), moved.version)
			}
			requireSnapshot(t, p.name, s, p.game(tb.id))
		}
	}
}

// A move made through one server arrives on a stream held by another.
func TestAMoveThroughOneServerArrivesOnAStreamHeldByAnother(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	sid := e.person("Sid")

	onFirst := e.watch(sid, tb.id, 0)
	onSecond := other.watch(sid.through(other), tb.id, 0)
	version := tb.seats[0].current(tb.id)
	onFirst.snapshotAt(version, nil)
	onSecond.snapshotAt(version, nil)

	// A move through the first server, heard on the second.
	actor, own := tb.toAct(tb.seats[0].game(tb.id))
	moved := tb.move(actor, own, 0)
	requireSnapshot(t, "the stream on the second server", onSecond.snapshotAt(moved.version, nil), sid.game(tb.id))
	requireSnapshot(t, "the stream on the first server", onFirst.snapshotAt(moved.version, nil), sid.game(tb.id))

	// And a move through the second, heard on the first.
	across := tb.through(other)
	actor, own = across.toAct(across.seats[0].game(tb.id))
	moved = across.move(actor, own, 0)
	requireSnapshot(t, "the stream on the first server", onFirst.snapshotAt(moved.version, nil), sid.game(tb.id))
	requireSnapshot(t, "the stream on the second server", onSecond.snapshotAt(moved.version, nil), sid.game(tb.id))
}

// ---- a game that is gone ----

// The host deleting a watched game ends every stream with deleted and no error.
func TestDeletingAWatchedGameEndsEveryStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	for _, tc := range []struct {
		name  string
		setup func() (int64, *gamer, []*gamer)
	}{
		{"an unstarted game", func() (int64, *gamer, []*gamer) {
			id, people := e.fullPregame("Lia", "Max")
			return id, people[0], people
		}},
		{"a game in progress", func() (int64, *gamer, []*gamer) {
			tb := e.startedTable("Ann", "Ben", "Cat", "Don")
			return tb.id, tb.seats[0], tb.seats[:]
		}},
	} {
		id, host, people := tc.setup()
		sid := e.person("Sid " + tc.name)
		watching := append(slices.Clone(people), sid)
		streams := make([]*watcher, len(watching))
		for i, p := range watching {
			streams[i] = e.watch(p, id, 0)
			streams[i].nextSnapshot()
		}
		gok(host, e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: host.current(id)})
		for _, w := range streams {
			w.expectDeleted()
		}
		// A stream opened now is answered that there is no such game.
		e.watch(sid, id, 0).failed(wantNotFound)
	}
}
