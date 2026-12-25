//go:build integration

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// wantTooManyStreams is the refusal of a stream over either limit.
var wantTooManyStreams = failure{
	connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
	map[string]string{api.RetryAfterParam: "10"},
}

func streamLimits(perUser, perAddress int) api.Limits {
	return api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: perUser, StreamsPerAddress: perAddress}
}

// ---- a server behind a trusted proxy ----

// cancelSignal forwards what is logged and sends on seen when a stream is
// logged as cancelled by its caller.
type cancelSignal struct {
	inner slog.Handler
	seen  chan struct{}
}

func (h cancelSignal) Enabled(context.Context, slog.Level) bool { return true }
func (h cancelSignal) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h cancelSignal) WithGroup(string) slog.Handler            { return h }
func (h cancelSignal) Handle(ctx context.Context, r slog.Record) error {
	err := h.inner.Handle(ctx, r)
	if strings.Contains(r.Message, "cancel") {
		h.seen <- struct{}{}
	}
	return err
}

type proxiedEnv struct {
	*streamEnv
	cancelled chan struct{}
}

// newProxiedEnv serves the whole API behind a trusted proxy, which the test's
// loopback connection is, so that a request can name its caller's address.
func newProxiedEnv(t *testing.T, limits api.Limits) *proxiedEnv {
	t.Helper()
	logs := &sink{}
	s := &streamEnv{
		gameEnv:  &gameEnv{t: t, acc: newAccounts(t, nil), logs: logs},
		stopping: make(chan struct{}),
		limits:   limits,
	}
	cancelled := make(chan struct{}, 64)
	log := slog.New(cancelSignal{inner: slogTo(logs).Handler(), seen: cancelled})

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
	t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	srv := start(t, api.NewHandler(api.Config{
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
		Proxies:     privateProxies(t),
		Limits:      limits,
	}))
	s.base = srv.URL + api.Prefix
	s.client = nommiev1connect.NewGameServiceClient(srv.Client(), s.base, compatible())
	return &proxiedEnv{streamEnv: s, cancelled: cancelled}
}

// awaitCancelled waits for the server to have finished with a stream whose
// caller went.
func (e *proxiedEnv) awaitCancelled() {
	e.t.Helper()
	select {
	case <-e.cancelled:
	case <-e.t.Context().Done():
		e.t.Fatal("the test ended before the stream was logged as cancelled")
	}
}

// ---- a stream of any kind ----

type heldStream struct {
	t      *testing.T
	msgs   chan any
	done   chan struct{}
	cancel context.CancelFunc
	// header and err are what the stream ended with; read them once msgs is
	// closed.
	header http.Header
	err    error
}

func holdStream[Req, Res any](t *testing.T, base, procedure string, msg *Req, header http.Header) *heldStream {
	t.Helper()
	client := connect.NewClient[Req, Res](http.DefaultClient, base+procedure)
	req := connect.NewRequest(msg)
	for k, v := range requestHeader(header) {
		req.Header()[k] = v
	}
	ctx, cancel := context.WithCancel(t.Context())
	h := &heldStream{t: t, msgs: make(chan any, 1<<10), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(h.done)
		defer close(h.msgs)
		stream, err := client.CallServerStream(ctx, req)
		if err != nil {
			h.err = err
			var ce *connect.Error
			if errors.As(err, &ce) {
				h.header = ce.Meta()
			}
			return
		}
		defer func() { _ = stream.Close() }()
		h.header = stream.ResponseHeader()
		for stream.Receive() {
			h.msgs <- stream.Msg()
		}
		h.err = stream.Err()
	}()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

// A streamKind opens one of the three streams of the API.
type streamKind struct {
	name string
	open func(t *testing.T, base string, game int64, header http.Header) *heldStream
}

var (
	gameStream = streamKind{"WatchGame", func(t *testing.T, base string, game int64, header http.Header) *heldStream {
		t.Helper()
		return holdStream[nommiev1.WatchGameRequest, nommiev1.WatchGameResponse](t, base,
			nommiev1connect.GameServiceWatchGameProcedure, &nommiev1.WatchGameRequest{GameId: game}, header)
	}}
	userStream = streamKind{"WatchUser", func(t *testing.T, base string, _ int64, header http.Header) *heldStream {
		t.Helper()
		return holdStream[nommiev1.WatchUserRequest, nommiev1.WatchUserResponse](t, base,
			nommiev1connect.UserServiceWatchUserProcedure, &nommiev1.WatchUserRequest{}, header)
	}}
	lobbyStream = streamKind{"WatchLobby", func(t *testing.T, base string, _ int64, header http.Header) *heldStream {
		t.Helper()
		return holdStream[nommiev1.WatchLobbyRequest, nommiev1.WatchLobbyResponse](t, base,
			nommiev1connect.LobbyServiceWatchLobbyProcedure, &nommiev1.WatchLobbyRequest{}, header)
	}}
	streamKinds = []streamKind{gameStream, userStream, lobbyStream}
)

// admitted requires the stream to have been served: it sends a message.
func (h *heldStream) admitted() *heldStream {
	h.t.Helper()
	h.next()
	return h
}

func (h *heldStream) next() any {
	h.t.Helper()
	select {
	case m, ok := <-h.msgs:
		if !ok {
			h.t.Fatalf("the stream ended (%v) where a message was due", h.err)
		}
		return m
	case <-h.t.Context().Done():
		h.t.Fatal("the test ended while waiting for a message")
	}
	return nil
}

// until passes over messages until one is as wanted.
func (h *heldStream) until(wanted func(any) bool) {
	h.t.Helper()
	for !wanted(h.next()) {
	}
}

// ended reads to the end of the stream and returns what it ended with.
func (h *heldStream) ended() error {
	h.t.Helper()
	for {
		select {
		case _, ok := <-h.msgs:
			if !ok {
				return h.err
			}
		case <-h.t.Context().Done():
			h.t.Fatal("the test ended while waiting for the end")
		}
	}
}

// refusedAs requires the stream to have sent nothing and ended as the failure
// says.
func (h *heldStream) refusedAs(want failure) {
	h.t.Helper()
	select {
	case m, ok := <-h.msgs:
		if ok {
			h.t.Fatalf("the stream was served (%v), want it refused with %v %v", m, want.code, want.params)
		}
	case <-h.t.Context().Done():
		h.t.Fatal("the test ended while waiting for the refusal")
	}
	if h.err == nil {
		h.t.Fatalf("the stream ended without an error, want %v", want.code)
	}
	requireFailure(h.t, h.err, h.header, want)
}

// as returns the headers of a signed-in caller at the address; an empty
// address names none.
func as(p *gamer, address string) http.Header {
	h := cookie(p.token)
	if address != "" {
		h.Set(ratelimit.ForwardedHeader, address)
	}
	return h
}

const (
	addressX = "203.0.113.7"
	addressY = "203.0.113.8"
)

// ---- the limit for each user ----

func TestAUsersStreamsOfEveryKindShareOneLimit(t *testing.T) {
	t.Parallel()
	e := newStreamEnvLimited(t, streamLimits(3, manyStreams))
	ann, bo := e.person("Ann"), e.person("Bo")
	id, version := ann.create("table")

	var held []*heldStream
	for _, k := range streamKinds {
		held = append(held, k.open(t, e.base, id, cookie(ann.token)).admitted())
	}
	for _, k := range streamKinds {
		t.Run(k.name, func(t *testing.T) {
			// Twice: a refused stream is not counted and gives nothing back.
			k.open(t, e.base, id, cookie(ann.token)).refusedAs(wantTooManyStreams)
			k.open(t, e.base, id, cookie(ann.token)).refusedAs(wantTooManyStreams)
			// The limit is each user's own.
			other := k.open(t, e.base, id, cookie(bo.token)).admitted()
			other.cancel()
		})
	}

	// The streams already open go on.
	gok(bo, e.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
	users := nommiev1connect.NewUserServiceClient(http.DefaultClient, e.base, compatible())
	gok(ann, users.SetDisplayName, &nommiev1.SetDisplayNameRequest{DisplayName: "Annie"})
	held[0].until(func(m any) bool {
		return m.(*nommiev1.WatchGameResponse).GetSnapshot().GetVersion() > version
	})
	held[1].until(func(m any) bool { return m.(*nommiev1.WatchUserResponse).GetAccount() != nil })
	held[2].until(func(m any) bool { return m.(*nommiev1.WatchLobbyResponse).GetLists() != nil })
}

func TestEachServerProcessCountsItsOwnStreams(t *testing.T) {
	t.Parallel()
	e := newStreamEnvLimited(t, streamLimits(1, 1))
	ann := e.person("Ann")
	_, otherBase := e.serve(discard())

	lobbyStream.open(t, e.base, 0, cookie(ann.token)).admitted()
	lobbyStream.open(t, otherBase, 0, cookie(ann.token)).admitted()
	lobbyStream.open(t, e.base, 0, cookie(ann.token)).refusedAs(wantTooManyStreams)
	lobbyStream.open(t, otherBase, 0, cookie(ann.token)).refusedAs(wantTooManyStreams)
}

// ---- the limit for each address ----

func TestStreamsFromOneAddressShareALimitWhoeverTheirUsersAre(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(10, 2))
	ann, bo, cy := e.person("Ann"), e.person("Bo"), e.person("Cy")
	id, _ := ann.create("table")

	gameStream.open(t, e.base, id, as(ann, addressX)).admitted()
	userStream.open(t, e.base, 0, as(bo, addressX)).admitted()
	for _, k := range streamKinds {
		k.open(t, e.base, id, as(cy, addressX)).refusedAs(wantTooManyStreams)
		k.open(t, e.base, id, as(ann, addressX)).refusedAs(wantTooManyStreams)
	}
	// A neighbouring IPv4 address has a count of its own.
	lobbyStream.open(t, e.base, 0, as(cy, addressY)).admitted()
}

func TestAnIPv6AddressIsLimitedByItsSlash64(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(10, 2))
	ann, bo, cy := e.person("Ann"), e.person("Bo"), e.person("Cy")

	lobbyStream.open(t, e.base, 0, as(ann, "2001:db8:1:2::1")).admitted()
	lobbyStream.open(t, e.base, 0, as(bo, "2001:db8:1:2::2")).admitted()
	lobbyStream.open(t, e.base, 0, as(cy, "2001:db8:1:2:ffff:ffff:ffff:ffff")).refusedAs(wantTooManyStreams)
	lobbyStream.open(t, e.base, 0, as(cy, "2001:db8:1:3::1")).admitted()
}

// ---- a refusal takes no place ----

func TestAStreamRefusedForItsUserTakesNoPlaceUnderItsAddress(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 2))
	ann, bo, cy := e.person("Ann"), e.person("Bo"), e.person("Cy")

	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	for range 3 {
		lobbyStream.open(t, e.base, 0, as(ann, addressX)).refusedAs(wantTooManyStreams)
	}
	lobbyStream.open(t, e.base, 0, as(bo, addressX)).admitted()
	lobbyStream.open(t, e.base, 0, as(cy, addressX)).refusedAs(wantTooManyStreams)
}

func TestAStreamRefusedForItsAddressTakesNoPlaceUnderItsUser(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 1))
	ann, bo := e.person("Ann"), e.person("Bo")

	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	for range 3 {
		lobbyStream.open(t, e.base, 0, as(bo, addressX)).refusedAs(wantTooManyStreams)
	}
	lobbyStream.open(t, e.base, 0, as(bo, addressY)).admitted()
}

// ---- a stream that ends frees its place ----

func TestAStreamWhoseCallerGoesFreesItsPlaces(t *testing.T) {
	t.Parallel()
	for _, k := range streamKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			e := newProxiedEnv(t, streamLimits(1, 1))
			ann, bo := e.person("Ann"), e.person("Bo")
			id, _ := ann.create("table")

			// Ann, then Bo at the same address, then Ann again: the last needs
			// Ann's own place back, and each needs the address's.
			for _, p := range []*gamer{ann, bo, ann} {
				s := k.open(t, e.base, id, as(p, addressX)).admitted()
				s.cancel()
				e.awaitCancelled()
			}
		})
	}
}

func TestAStreamOfADeletedGameFreesItsPlaces(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 1))
	ann, bo := e.person("Ann"), e.person("Bo")
	id, version := ann.create("table")

	s := gameStream.open(t, e.base, id, as(ann, addressX)).admitted()
	gok(ann, e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: version})
	if err := s.ended(); err != nil {
		t.Fatalf("the stream of the deleted game ended with %v", err)
	}
	// A stream of the game that is gone ends in an error, and frees too.
	gameStream.open(t, e.base, id, as(ann, addressX)).refusedAs(wantNotFound)
	lobbyStream.open(t, e.base, 0, as(bo, addressX)).admitted().cancel()
	e.awaitCancelled()
	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
}

func TestAStreamEndedByAStoppingServerFreesItsPlaces(t *testing.T) {
	t.Parallel()
	for _, k := range streamKinds {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			e := newProxiedEnv(t, streamLimits(1, 1))
			ann := e.person("Ann")
			id, _ := ann.create("table")

			s := k.open(t, e.base, id, as(ann, addressX)).admitted()
			close(e.stopping)
			if err := s.ended(); err != nil {
				t.Fatalf("the stream ended with %v, want no error", err)
			}
			// Refused for the stop, not for a place still held; and again, so
			// that the refusal for the stop held none either.
			k.open(t, e.base, id, as(ann, addressX)).refusedAs(wantUnavailable)
			k.open(t, e.base, id, as(ann, addressX)).refusedAs(wantUnavailable)
		})
	}
}

func TestAStreamThatFailsOrPanicsFreesItsPlaces(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-1", "one@example.test", "One")

	for name, c := range map[string]struct {
		end  func() error
		want connect.Code
	}{
		"returns":         {func() error { return nil }, 0},
		"returns a fault": {func() error { return errors.New(secret) }, connect.CodeInternal},
		"panics":          {func() error { panic(secret) }, connect.CodeInternal},
		"aborts":          {func() error { panic(http.ErrAbortHandler) }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			ran := make(chan struct{}, 8)
			impl := streamFunc(func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
				ran <- struct{}{}
				return c.end()
			})
			srv := serveStream(t, impl, api.NewInterceptor(discard(), uncheckedStreams(), 1, 1), a.front())
			for i := range 3 {
				_, err := callStream(t, srv.URL, srv.Client(), cookie(token))
				if c.want != 0 && connect.CodeOf(err) != c.want {
					t.Fatalf("stream %d ended with %v, want %v", i+1, err, c.want)
				}
				if len(ran) != i+1 {
					t.Fatalf("stream %d was not served: %v", i+1, err)
				}
			}
		})
	}
}

// ---- unary calls ----

func TestUnaryCallsAreNeitherRefusedNorCounted(t *testing.T) {
	t.Parallel()
	e := newStreamEnvLimited(t, streamLimits(1, 1))
	ann := e.person("Ann")

	var id int64
	for range 3 {
		id, _ = ann.create("table")
		ann.game(id)
	}
	gameStream.open(t, e.base, id, cookie(ann.token)).admitted()
	for range 3 {
		ann.create("table")
		ann.game(id)
	}
	lobbyStream.open(t, e.base, 0, cookie(ann.token)).refusedAs(wantTooManyStreams)
}

// ---- what is logged ----

func TestARefusedStreamIsLoggedAsARefusedCallWithNoAddress(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		limits api.Limits
		second string
	}{
		"over the user's limit":    {streamLimits(1, 10), "2001:db8:77:88::1"},
		"over the address's limit": {streamLimits(10, 1), "2001:db8:77:88::2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newProxiedEnv(t, c.limits)
			ann := e.person("Ann")
			lobbyStream.open(t, e.base, 0, as(ann, "2001:db8:77:88::1")).admitted()
			userStream.open(t, e.base, 0, as(ann, c.second)).refusedAs(wantTooManyStreams)

			var opened, failed []logged
			for _, l := range e.logs.all() {
				switch l.msg {
				case streamOpened:
					opened = append(opened, l)
				case "call failed":
					failed = append(failed, l)
				}
				for _, address := range []string{"2001:db8", "127.0.0.1", "::1"} {
					if strings.Contains(l.text(), address) {
						t.Errorf("a line holds the address %s: %v", address, l)
					}
				}
			}
			if len(opened) != 1 || opened[0].attrs["procedure"] != nommiev1connect.LobbyServiceWatchLobbyProcedure {
				t.Errorf("the lines of opened streams are %v, want one, of the admitted stream", opened)
			}
			if len(failed) != 1 {
				t.Fatalf("%d lines say a call failed, want 1: %v", len(failed), failed)
			}
			line := failed[0]
			if line.attrs["procedure"] != nommiev1connect.UserServiceWatchUserProcedure {
				t.Errorf("the line names %q", line.attrs["procedure"])
			}
			if !strings.Contains(line.attrs["code"], "RATE_LIMITED") {
				t.Errorf("the line's code is %q, want RATE_LIMITED", line.attrs["code"])
			}
			if line.level != slog.LevelInfo {
				t.Errorf("logged at %v, want info", line.level)
			}
		})
	}
}

func TestTheLogTellsWhichLimitRefusedAStream(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 1))
	ann, bo := e.person("Ann"), e.person("Bo")
	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	lobbyStream.open(t, e.base, 0, as(ann, addressY)).refusedAs(wantTooManyStreams) // the user's
	lobbyStream.open(t, e.base, 0, as(bo, addressX)).refusedAs(wantTooManyStreams)  // the address's

	var reasons []string
	for _, l := range e.logs.all() {
		if l.msg == "call failed" {
			reasons = append(reasons, l.attrs["error"])
		}
	}
	if len(reasons) != 2 {
		t.Fatalf("%d lines say a call failed, want 2: %v", len(reasons), reasons)
	}
	if reasons[0] == "" || reasons[1] == "" || reasons[0] == reasons[1] {
		t.Errorf("the two refusals are logged with the errors %q and %q, want them to differ", reasons[0], reasons[1])
	}
}

// ---- a caller refused for something else ----

func TestASignedOutStreamIsRefusedForThatAndTakesNoPlace(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 1))
	ann := e.person("Ann")
	nobody := http.Header{ratelimit.ForwardedHeader: {addressX}}

	lobbyStream.open(t, e.base, 0, nobody).refusedAs(wantUnauthenticated)
	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	// With the address full too.
	lobbyStream.open(t, e.base, 0, nobody).refusedAs(wantUnauthenticated)
}

func TestAStreamFromAnOldPageIsRefusedForThatAndTakesNoPlace(t *testing.T) {
	t.Parallel()
	e := newProxiedEnv(t, streamLimits(1, 1))
	ann := e.person("Ann")
	sent := strconv.Itoa(compatibility.Number - 1)
	old := as(ann, addressX)
	old.Set(api.CompatibilityHeader, sent)

	lobbyStream.open(t, e.base, 0, old).refusedAs(tooOldFailure(sent))
	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	// With both limits full too.
	lobbyStream.open(t, e.base, 0, old).refusedAs(tooOldFailure(sent))
}

func TestAStreamOverTheRateLimitIsRefusedForThatAndTakesNoPlace(t *testing.T) {
	t.Parallel()
	limits := streamLimits(2, 10)
	limits.Calls = slow(1)
	e := newProxiedEnv(t, limits)
	ann := e.person("Ann")

	rateLimited := func(address string) {
		t.Helper()
		s := lobbyStream.open(t, e.base, 0, as(ann, address))
		err := s.ended()
		params := refusedWith(t, err, connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED)
		// The wait is the rate limit's, of up to an hour, not the ten seconds
		// of a caller with too many streams open.
		if wait, convErr := strconv.Atoi(params[api.RetryAfterParam]); convErr != nil || wait <= 10 {
			t.Errorf("retry_after = %q, want the rate limit's wait", params[api.RetryAfterParam])
		}
	}
	lobbyStream.open(t, e.base, 0, as(ann, addressX)).admitted()
	rateLimited(addressX) // with a place to spare
	lobbyStream.open(t, e.base, 0, as(ann, addressY)).admitted()
	rateLimited(addressX) // with none to spare
}
