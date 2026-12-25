//go:build integration

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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
	"github.com/robpatriot/nommie/internal/ratelimit"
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

// A table change in the pregame arrives too, with each viewer's own choices.
func TestATableChangeArrivesOnTheStreamsOfAPregame(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	sid := e.person("Sid")
	everyone := append(slices.Clone(people), sid)
	streams := make([]*watcher, len(everyone))
	for i, p := range everyone {
		streams[i] = e.watch(p, id, 0)
		streams[i].nextSnapshot()
	}
	v := gok(people[1], e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: people[1].current(id), Ready: true}).GetVersion()
	for i, p := range everyone {
		s := streams[i].snapshotAt(v, nil)
		requireSnapshot(t, p.name, s, p.game(id))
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

// Two connections race to make the same seat's move: exactly one succeeds, the
// other is refused with VERSION_CONFLICT, and a stream sees exactly one new
// version for the race.
func TestTwoRacingMovesOfOneSeatMakeOneVersion(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	sid := e.person("Sid")
	live := other.watch(sid.through(other), tb.id, 0)
	version := tb.seats[0].current(tb.id)
	live.snapshotAt(version, nil)

	for round := range 6 {
		actor, own := tb.toAct(tb.seats[0].game(tb.id))
		if own.GetVersion() != version {
			t.Fatalf("round %d: the game is at version %d, want %d", round, own.GetVersion(), version)
		}
		// Two different moves, where the snapshot offers two, from two servers.
		first, last := raceMoves(t, tb, own)
		results := make([]error, 2)
		versions := make([]int64, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, c := range []struct {
			who  *gamer
			move func(*gamer) (int64, error)
		}{{actor, first}, {actor.through(other), last}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				versions[i], results[i] = c.move(c.who)
			}()
		}
		close(start)
		wg.Wait()

		var won, lost int
		for i, err := range results {
			if err == nil {
				won++
				if versions[i] != version+1 {
					t.Errorf("round %d: the move that won answered version %d, want %d", round, versions[i], version+1)
				}
				continue
			}
			lost++
			refusedWith(t, err, connect.CodeAborted, nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT)
		}
		if won != 1 || lost != 1 {
			t.Fatalf("round %d: %d moves succeeded and %d were refused, want one of each: %v", round, won, lost, results)
		}

		// The stream is sent the one new version, and then the next race's:
		// a version never repeats.
		version++
		s := live.snapshotAt(version, nil)
		requireSnapshot(t, "the watcher", s, sid.game(tb.id))
	}
}

// raceMoves returns two calls that make a move for the person to act, from
// what their snapshot offers. They differ where the snapshot offers two.
func raceMoves(t *testing.T, tb *gameTable, own *nommiev1.GameSnapshot) (first, last func(*gamer) (int64, error)) {
	t.Helper()
	id, version := tb.id, own.GetVersion()
	pick := func(n int) (int, int) { return 0, n - 1 }
	switch {
	case own.GetBidding() != nil:
		var allowed []int32
		for _, o := range own.GetBidding().GetOptions() {
			if o.GetRefused() == nommiev1.BidReason_BID_REASON_UNSPECIFIED {
				allowed = append(allowed, o.GetTricks())
			}
		}
		a, b := pick(len(allowed))
		bid := func(tricks int32) func(*gamer) (int64, error) {
			return func(p *gamer) (int64, error) {
				return gver(p, p.g.client.Bid, &nommiev1.BidRequest{GameId: id, Version: version, Tricks: proto.Int32(tricks)})
			}
		}
		return bid(allowed[a]), bid(allowed[b])
	case own.GetTrumpSelection() != nil:
		choices := own.GetTrumpSelection().GetChoices()
		a, b := pick(len(choices))
		choose := func(trump nommiev1.Trump) func(*gamer) (int64, error) {
			return func(p *gamer) (int64, error) {
				return gver(p, p.g.client.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: id, Version: version, Trump: trump})
			}
		}
		return choose(choices[a]), choose(choices[b])
	case own.GetPlaying() != nil:
		playable := own.GetPlaying().GetPlayable()
		a, b := pick(len(playable))
		play := func(card *nommiev1.Card) func(*gamer) (int64, error) {
			return func(p *gamer) (int64, error) {
				return gver(p, p.g.client.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: version, Card: card})
			}
		}
		return play(playable[a]), play(playable[b])
	}
	t.Fatalf("no move is due in phase %v", phaseOf(own))
	return nil, nil
}

// An action that changes nothing sends nothing: the next snapshot, after a real
// change, is at the next version.
func TestAnActionThatChangesNothingSendsNothing(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	host, other := people[0], people[1]
	v := gok(host, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true}).GetVersion()

	w := e.watch(other, id, 0)
	if s := w.nextSnapshot(); s.GetVersion() != v {
		t.Fatalf("the stream opens at version %d, want %d", s.GetVersion(), v)
	}
	again := gok(host, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: v, Ready: true}).GetVersion()
	if again != v {
		t.Fatalf("marking ready twice moved version %d to %d", v, again)
	}
	next := gok(other, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: v, Ready: true}).GetVersion()
	if next != v+1 {
		t.Fatalf("a real change moved version %d to %d", v, next)
	}
	// Were the unchanged action sent, it would arrive first, at version v.
	if s := w.nextSnapshot(); s.GetVersion() != v+1 {
		t.Fatalf("the next snapshot is of version %d, want %d", s.GetVersion(), v+1)
	}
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

// The last person leaving a watched unstarted game deletes it, and every stream
// says so.
func TestTheLastPersonLeavingAWatchedPregameEndsEveryStream(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	sid := e.person("Sid")
	spectator := e.watch(sid, id, 0)
	spectator.nextSnapshot()
	staying := e.watch(people[1], id, 0)
	staying.nextSnapshot()

	// The first to leave changes the game; it is not gone.
	v := gok(people[0], e.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: people[0].current(id)}).GetVersion()
	if s := spectator.snapshotAt(v, nil); s.GetPregame() == nil {
		t.Fatalf("after one person left, the spectator is sent %v", phaseOf(s))
	}
	staying.snapshotAt(v, nil)

	res := gok(people[1], e.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: v})
	if res.GetVersion() != 0 {
		t.Fatalf("the last person leaving is answered version %d, want 0 for a deleted game", res.GetVersion())
	}
	spectator.expectDeleted()
	staying.expectDeleted()
}

// ---- refusals ----

func TestWatchingAGameThatDoesNotExistIsRefused(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Pia")
	e.watch(p, missingGameID, 0).failed(wantNotFound)
	// Holding a version of it changes nothing.
	e.watch(p, missingGameID, 5).failed(wantNotFound)
}

func TestWatchingSignedOutIsRefused(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, _ := e.person("Pia").create("table")
	e.watchWith(e.client, "nobody", "", id, 0).failed(wantUnauthenticated)
	e.watchWith(e.client, "a stale session", "not-a-session", id, 0).failed(wantUnauthenticated)
}

// A stream counts against the rate limit as one call, whatever it sends.
func TestAStreamCountsAsOneCallAgainstTheRateLimit(t *testing.T) {
	t.Parallel()
	e := newStreamEnvLimited(t, api.Limits{
		Calls:             ratelimit.Limit{Burst: 3, Every: time.Hour},
		SignIn:            gameLimit,
		StreamsPerUser:    manyStreams,
		StreamsPerAddress: manyStreams,
	})
	p := e.person("Pia")
	id, _ := p.create("table") // one
	first := e.watch(p, id, 0) // two
	first.nextSnapshot()
	// Changes sent on the stream count nothing: this is the third call, and is
	// within the burst.
	second := e.watch(p, id, 0)
	second.nextSnapshot()

	third := e.watch(p, id, 0)
	err := third.expectEnd()
	params := refusedWith(t, err, connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED)
	if n, convErr := strconv.Atoi(params[api.RetryAfterParam]); convErr != nil || n < 1 {
		t.Errorf("retry_after = %q, want whole seconds, at least 1", params[api.RetryAfterParam])
	}
}

// ---- stopping ----

// Closing Config.Stopping ends an open stream without an error and without
// deleted; a stream opened afterwards is answered SERVICE_UNAVAILABLE.
func TestStoppingTheServerEndsOpenStreamsCleanly(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	streams := []*watcher{e.watch(people[0], id, 0), e.watch(people[1], id, 0)}
	for _, w := range streams {
		w.nextSnapshot()
	}
	close(e.stopping)
	for _, w := range streams {
		if err := w.expectEnd(); err != nil {
			t.Errorf("%s: the stream ended with %v, want no error", w.name, err)
		}
	}
	e.watch(people[0], id, 0).failed(wantUnavailable)
	// Whatever the caller holds.
	e.watch(people[0], id, people[0].current(id)).failed(wantUnavailable)
}

// ---- the caller going away ----

// tap forwards what is logged and says when a line names the procedure,
// other than the one a stream logs as it opens.
type tap struct {
	inner     slog.Handler
	procedure string
	seen      chan struct{}
}

func (h tap) Enabled(ctx context.Context, level slog.Level) bool { return h.inner.Enabled(ctx, level) }
func (h tap) WithAttrs([]slog.Attr) slog.Handler                 { return h }
func (h tap) WithGroup(string) slog.Handler                      { return h }
func (h tap) Handle(ctx context.Context, r slog.Record) error {
	err := h.inner.Handle(ctx, r)
	if r.Message == "stream opened" {
		return err
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "procedure" && a.Value.String() == h.procedure {
			select {
			case h.seen <- struct{}{}:
			default:
			}
		}
		return true
	})
	return err
}

// A caller that closes its stream is logged as a cancelled call, at info
// level, and never as an internal fault.
func TestACallerClosingItsStreamIsLoggedAsCancelled(t *testing.T) {
	t.Parallel()
	logs := &sink{}
	seen := make(chan struct{}, 16)
	e := &streamEnv{
		gameEnv:  &gameEnv{t: t, acc: newAccounts(t, nil), logs: logs},
		stopping: make(chan struct{}),
		limits:   api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	}
	e.client, e.base = e.serve(slog.New(tap{inner: slogTo(logs).Handler(), procedure: nommiev1connect.GameServiceWatchGameProcedure, seen: seen}))

	id, people := e.fullPregame("Lia", "Max")
	w := e.watch(people[0], id, 0)
	w.nextSnapshot()
	w.cancel()
	select {
	case <-seen:
	case <-t.Context().Done():
		t.Fatal("the test ended before the stream was logged")
	}
	<-w.done

	lines := logs.about(nommiev1connect.GameServiceWatchGameProcedure)
	if len(lines) != 1 {
		t.Fatalf("%d lines name the stream, want 1: %v", len(lines), lines)
	}
	line := lines[0]
	if line.level != slog.LevelInfo {
		t.Errorf("logged at %v, want info", line.level)
	}
	if !strings.Contains(strings.ToLower(line.msg), "cancel") {
		t.Errorf("the line says %q, want a cancelled call", line.msg)
	}
	for _, l := range logs.all() {
		if strings.Contains(l.text(), "INTERNAL") {
			t.Errorf("a line names an internal fault: %v", l)
		}
	}
}

// ---- a round's last trick ----

// Before any round is completed a snapshot has no last trick. Once round 1 is
// completed the bidding of round 2 holds its final trick, with four cards, its
// leader and its winner, the same for every viewer and on the stream, and it
// stays through the next phases.
func TestTheLastTrickOfARoundIsInTheNextSnapshots(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	sid := e.person("Sid")
	live := e.watch(sid, tb.id, 0)

	type play struct {
		seat nommiev1.Seat
		card *nommiev1.Card
	}
	var (
		plays []play
		trump nommiev1.Trump
	)
	unset := func(s *nommiev1.GameSnapshot) {
		t.Helper()
		if last := progressOf(s).GetLastTrick(); last != nil {
			t.Errorf("round %d, version %d: last_trick is set before any round is completed: %v", roundOf(s).GetNumber(), s.GetVersion(), last)
		}
	}
	snap := tb.seats[0].game(tb.id)
	unset(snap)
	for moves := 0; roundOf(snap).GetNumber() == 1; moves++ {
		if moves > 200 {
			t.Fatal("round 1 did not end")
		}
		actor, own := tb.toAct(snap)
		unset(own)
		seat := roundOf(own).GetToAct()
		picked := tb.move(actor, own, moves*7+3)
		if own.GetTrumpSelection() != nil {
			trump = picked.trump
		}
		if picked.card != nil {
			plays = append(plays, play{seat, picked.card})
		}
		snap = actor.game(tb.id)
	}
	if phaseOf(snap) != nommiev1.Phase_PHASE_BIDDING || roundOf(snap).GetNumber() != 2 {
		t.Fatalf("after round 1 the game is in %v, round %d, want the bidding of round 2", phaseOf(snap), roundOf(snap).GetNumber())
	}
	if len(plays) != 4*int(gameHandSizes[0]) {
		t.Fatalf("round 1 took %d cards, want %d", len(plays), 4*gameHandSizes[0])
	}

	// The final trick, from the last four cards played.
	final := plays[len(plays)-4:]
	want := &nommiev1.Trick{Leader: final[0].seat, Cards: make([]*nommiev1.Card, 4)}
	for _, p := range final {
		want.Cards[p.seat-1] = p.card
	}
	want.Winner = trickWinner(trump, want)

	check := func(who string, s *nommiev1.GameSnapshot) {
		t.Helper()
		got := progressOf(s).GetLastTrick()
		if got == nil {
			t.Errorf("%s: last_trick is unset in %v of round %d", who, phaseOf(s), roundOf(s).GetNumber())
			return
		}
		if len(got.GetCards()) != 4 {
			t.Errorf("%s: the last trick has %d cards, want 4", who, len(got.GetCards()))
		}
		if !proto.Equal(got, want) {
			t.Errorf("%s: last_trick is\n%v\nwant\n%v", who, got, want)
		}
	}
	for _, p := range append(slices.Clone(tb.seats[:]), sid) {
		check(p.name, p.game(tb.id))
	}
	// On the stream too: every snapshot of round 1 had none.
	onStream := live.snapshotAt(snap.GetVersion(), func(s *nommiev1.GameSnapshot) {
		if s.GetVersion() < snap.GetVersion() {
			unset(s)
		}
	})
	check("the stream", onStream)
	requireSnapshot(t, "the stream", onStream, sid.game(tb.id))

	// Through the bidding, the choice of trump and the first card of round 2.
	for range 4 + 1 + 4 + 1 {
		actor, own := tb.toAct(snap)
		picked := tb.move(actor, own, 1)
		snap = actor.game(tb.id)
		for _, p := range append(slices.Clone(tb.seats[:]), sid) {
			check(p.name+" in round 2", p.game(tb.id))
		}
		check("the stream in round 2", live.snapshotAt(picked.version, nil))
	}
	if roundOf(snap).GetNumber() != 2 || phaseOf(snap) != nommiev1.Phase_PHASE_PLAYING {
		t.Fatalf("expected to be playing round 2, the game is in %v of round %d", phaseOf(snap), roundOf(snap).GetNumber())
	}
}
