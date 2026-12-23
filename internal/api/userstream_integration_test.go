//go:build integration

package api_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/storage"
)

// ---- reading a user stream ----

// userWatcher is an open WatchUser, read by the test one message at a time.
type userWatcher struct {
	t      *testing.T
	name   string
	msgs   chan *nommiev1.WatchUserResponse
	done   chan struct{}
	cancel context.CancelFunc
	header http.Header
	// err is what the stream ended with; read it once msgs is closed.
	err error
	// accountFirst is set while the account message every stream opens with is
	// yet to be taken: the first next requires it and passes over it.
	accountFirst bool
}

// watchUser opens a stream whose opening account message is taken by the
// first read, so that a test of the list reads the list.
func (g *gameEnv) watchUser(p *gamer, lastToken string) *userWatcher {
	g.t.Helper()
	return g.watchUserWith(p.name, p.token, lastToken)
}

// watchUserWith opens a stream. An empty session token sends no session.
func (g *gameEnv) watchUserWith(name, session, lastToken string) *userWatcher {
	g.t.Helper()
	w := g.watchUserRaw(name, session, lastToken)
	w.accountFirst = true
	return w
}

// watchUserRaw opens a stream and takes nothing from it: next returns the
// opening account message too.
func (g *gameEnv) watchUserRaw(name, session, lastToken string) *userWatcher {
	g.t.Helper()
	hc := &http.Client{}
	g.t.Cleanup(hc.CloseIdleConnections)
	client := nommiev1connect.NewUserServiceClient(hc, g.base, compatible())
	ctx, cancel := context.WithCancel(g.t.Context())
	w := &userWatcher{
		t: g.t, name: name, cancel: cancel,
		msgs: make(chan *nommiev1.WatchUserResponse, 1<<14),
		done: make(chan struct{}),
	}
	req := connect.NewRequest(&nommiev1.WatchUserRequest{LastToken: lastToken})
	if session != "" {
		req.Header().Set("Cookie", sessionCookie+"="+session)
	}
	go func() {
		defer close(w.done)
		defer close(w.msgs)
		stream, err := client.WatchUser(ctx, req)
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
	g.t.Cleanup(func() {
		cancel()
		<-w.done
	})
	return w
}

// next returns the next message, and fails the test if the stream has ended.
// On a stream opened by watchUser it first requires the account message and
// passes over it.
func (w *userWatcher) next() *nommiev1.WatchUserResponse {
	w.t.Helper()
	if w.accountFirst {
		w.accountFirst = false
		if m := w.read(); m.GetAccount() == nil {
			w.t.Fatalf("%s: the first message is %v, want the account", w.name, m)
		}
	}
	return w.read()
}

// read returns the next message as it comes.
func (w *userWatcher) read() *nommiev1.WatchUserResponse {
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

// nextList returns the next list, passing over heartbeats.
func (w *userWatcher) nextList() *nommiev1.WaitingGames {
	w.t.Helper()
	for {
		m := w.next()
		switch {
		case m.GetWaitingGames() != nil:
			return m.GetWaitingGames()
		case m.GetHeartbeat() != nil:
		default:
			w.t.Fatalf("%s: a list was due, got %v", w.name, m)
		}
	}
}

// requireList requires the next list to hold exactly the games, in order,
// with a token, and returns it.
func (w *userWatcher) requireList(games ...int64) *nommiev1.WaitingGames {
	w.t.Helper()
	list := w.nextList()
	if got := list.GetGameIds(); !slices.Equal(got, games) && (len(got) != 0 || len(games) != 0) {
		w.t.Errorf("%s: the list is %v, want %v", w.name, got, games)
	}
	if list.GetToken() == "" {
		w.t.Errorf("%s: the list %v has an empty token", w.name, list.GetGameIds())
	}
	return list
}

// expectEnd requires the stream to end, with no message, and returns the error
// it ended with.
func (w *userWatcher) expectEnd() error {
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

// failed requires the stream to have ended as the failure says, with no
// message before it.
func (w *userWatcher) failed(want failure) {
	w.t.Helper()
	err := w.expectEnd()
	if err == nil {
		w.t.Fatalf("%s: the stream ended without an error, want %v", w.name, want.code)
	}
	requireFailure(w.t, err, w.header, want)
}

// failedAfterAccount requires the stream to have sent its account, which the
// failing read of the list does not hold back, and then ended as the failure
// says, with nothing between.
func (w *userWatcher) failedAfterAccount(want failure) {
	w.t.Helper()
	if m := w.read(); m.GetAccount() == nil {
		w.t.Fatalf("%s: the first message is %v, want the account", w.name, m)
	}
	w.accountFirst = false
	w.failed(want)
}

// requireLists requires each stream's next list to hold exactly the games.
func requireLists(streams []*userWatcher, games ...int64) {
	for _, w := range streams {
		w.t.Helper()
		w.requireList(games...)
	}
}

// ---- the list ----

// A signed-in user with no games is sent an empty list, with a token, and is
// sent it again by any stream that holds no token.
func TestAUserWithNoGamesIsSentAnEmptyList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Pia")

	first := e.watchUser(p, "").requireList()
	again := e.watchUser(p, "").requireList()
	if first.GetToken() != again.GetToken() {
		t.Errorf("the same list has the tokens %q and %q", first.GetToken(), again.GetToken())
	}
}

// seatedPregame creates an unstarted game for the first person and seats the
// others in it, in order. Nobody is ready.
func seatedPregame(people []*gamer) int64 {
	g := people[0].g
	g.t.Helper()
	id, _ := people[0].create("table")
	for _, p := range people[1:] {
		gok(p, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: p.current(id)})
	}
	return id
}

// readyAll has every person mark themselves ready.
func readyAll(id int64, people []*gamer) {
	people[0].g.t.Helper()
	for _, p := range people {
		ready(p, id)
	}
}

// startPregame has everyone ready and the first person start the game, and
// returns the person due to bid.
func startPregame(id int64, people []*gamer) *gamer {
	g := people[0].g
	g.t.Helper()
	readyAll(id, people)
	host := people[0]
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	return people[roundOf(host.game(id)).GetToAct()-1]
}

// requireHeld requires that a stream opened holding the token is answered with
// a heartbeat of that token: the list is the one the token names.
func (g *gameEnv) requireHeld(p *gamer, token string) {
	g.t.Helper()
	m := g.watchUser(p, token).next()
	if m.GetHeartbeat() == nil || m.GetHeartbeat().GetToken() != token {
		g.t.Errorf("%s: a stream holding the list of token %q was sent %v, want a heartbeat of it", p.name, token, m)
	}
}

// Creating a game, sitting in its pregame unready, and being ready in it, leave
// the host's list and the guests' lists empty: a game that has not started
// waits on nobody.
func TestAPregameIsInNobodysList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	people := []*gamer{e.person("Hana"), e.person("Amy"), e.person("Bo"), e.person("Cy")}
	tokens := make([]string, len(people))
	for i, p := range people {
		tokens[i] = e.watchUser(p, "").requireList().GetToken()
	}
	held := func(what string) {
		t.Helper()
		for i, p := range people {
			e.requireHeld(p, tokens[i])
			if got := e.watchUser(p, "").requireList().GetToken(); got != tokens[i] {
				t.Errorf("%s: %s: the list has the token %q, want the empty list's %q", what, p.name, got, tokens[i])
			}
		}
	}

	host := people[0]
	id, _ := host.create("table")
	held("after creating")
	for _, p := range people[1:] {
		join(p, id)
	}
	held("with every seat taken, nobody ready")
	readyAll(id, people)
	held("with every human ready, not started")
}

// Once four humans have started the game it is in the list of the player due
// to bid, and in nobody else's.
func TestAStartedGameIsInTheListOfThePlayerDue(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	people := []*gamer{e.person("Hana"), e.person("Amy"), e.person("Bo"), e.person("Cy")}
	id := seatedPregame(people)
	streams := make([]*userWatcher, len(people))
	tokens := make([]string, len(people))
	for i, p := range people {
		streams[i] = e.watchUser(p, "")
		tokens[i] = streams[i].requireList().GetToken()
	}

	due := startPregame(id, people)
	for i, p := range people {
		if p == due {
			list := streams[i].requireList(id)
			if list.GetToken() == tokens[i] {
				t.Errorf("the lists [] and [%d] have the same token %q", id, list.GetToken())
			}
			if got := e.watchUser(p, "").requireList(id).GetToken(); got != list.GetToken() {
				t.Errorf("the same list has the tokens %q and %q", list.GetToken(), got)
			}
		} else {
			e.requireHeld(p, tokens[i])
		}
	}
}

// A game in which a human is due leaves the list once the game is deleted by
// the host.
func TestADeletedGameLeavesTheList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Hana", "Amy", "Bo", "Cy")
	due, _ := tb.toAct(tb.seats[0].game(tb.id))
	w := e.watchUser(due, "")
	w.requireList(tb.id)

	host := tb.seats[0]
	gok(host, e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: host.current(tb.id)})
	w.requireList()
}

// With four humans seated, a bid by the player due takes the game out of their
// list and puts it in the next player's, and the other two are sent nothing
// new by it.
func TestABidMovesTheGameToTheNextPlayersList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")

	streams := map[*gamer]*userWatcher{}
	snap := tb.seats[0].game(tb.id)
	due, _ := tb.toAct(snap)
	for _, p := range tb.seats {
		streams[p] = e.watchUser(p, "")
		if p == due {
			streams[p].requireList(tb.id)
		} else {
			streams[p].requireList()
		}
	}

	// Three bids. A player who is neither the one who bid nor the one next is
	// read only when the game reaches them: were a bid to have sent them its
	// own list, that would be the first message they are found to hold.
	for range 3 {
		actor, own := tb.toAct(snap)
		tb.move(actor, own, 0)
		snap = actor.game(tb.id)
		next, _ := tb.toAct(snap)
		if next == actor {
			t.Fatalf("after %s bid, the game still waits on them", actor.name)
		}
		streams[actor].requireList()
		streams[next].requireList(tb.id)
	}
}

// ---- last_token ----

func TestLastTokenOfTheCurrentListGetsAHeartbeatFirst(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	people := []*gamer{e.person("Hana"), e.person("Amy"), e.person("Bo"), e.person("Cy")}
	id := seatedPregame(people)
	tokens := make([]string, len(people))
	held := make([]*userWatcher, len(people))
	for i, p := range people {
		tokens[i] = e.watchUser(p, "").requireList().GetToken()
		// Holding the list as it stands: a heartbeat of its token, and no list.
		held[i] = e.watchUser(p, tokens[i])
		m := held[i].next()
		if m.GetHeartbeat() == nil || m.GetHeartbeat().GetToken() != tokens[i] {
			t.Fatalf("%s: the first message is %v, want a heartbeat of token %q", p.name, m, tokens[i])
		}
	}

	// No list is sent until the list changes; then it is the first one.
	due := startPregame(id, people)
	var p *gamer
	var token string
	var list *nommiev1.WaitingGames
	for i, q := range people {
		if q == due {
			p, token = q, tokens[i]
			list = held[i].requireList(id)
		}
	}
	if list.GetToken() == token {
		t.Errorf("a different list has the token %q of the one before", token)
	}

	// An old token is sent the list; the current token a heartbeat of it.
	stale := e.watchUser(p, token)
	if got := stale.next().GetWaitingGames(); got == nil || !slices.Equal(got.GetGameIds(), []int64{id}) || got.GetToken() != list.GetToken() {
		t.Errorf("a stale token was sent %v, want the list [%d] with token %q", got, id, list.GetToken())
	}
	current := e.watchUser(p, list.GetToken())
	if hb := current.next().GetHeartbeat(); hb == nil || hb.GetToken() != list.GetToken() {
		t.Errorf("the current token was not answered with a heartbeat of it")
	}
	// A token that names no list is sent the list too.
	unknown := e.watchUser(p, "not-a-token")
	if got := unknown.next().GetWaitingGames(); got == nil || !slices.Equal(got.GetGameIds(), []int64{id}) {
		t.Errorf("a token naming no list was sent %v, want the list [%d]", got, id)
	}
}

// An empty last_token means nothing is held: the list is sent even when empty,
// and another caller's token is not the current list's.
func TestAnEmptyLastTokenIsAlwaysSentTheList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Pia")
	token := e.watchUser(p, "").requireList().GetToken()
	m := e.watchUser(p, "").next()
	if m.GetWaitingGames() == nil {
		t.Fatalf("an empty last_token was sent %v, want the list", m)
	}
	if m.GetWaitingGames().GetToken() != token {
		t.Errorf("the same list was sent with tokens %q and %q", token, m.GetWaitingGames().GetToken())
	}
}

// ---- two servers ----

// A move made through one server reaches a user stream held by the other, in
// both directions.
func TestAMoveThroughOneServerReachesAUserStreamHeldByAnother(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	across := tb.through(other)

	snap := tb.seats[0].game(tb.id)
	due, _ := tb.toAct(snap)
	// Every player has a stream on each server.
	on := map[int64][]*userWatcher{}
	for i, p := range tb.seats {
		on[p.id] = []*userWatcher{e.watchUser(p, ""), other.watchUser(across.seats[i], "")}
		if p == due {
			requireLists(on[p.id], tb.id)
		} else {
			requireLists(on[p.id])
		}
	}

	for round, table := range []*gameTable{tb, across, tb} {
		actor, own := table.toAct(snap)
		table.move(actor, own, 0)
		snap = tb.seats[0].game(tb.id)
		next, _ := tb.toAct(snap)
		if next.id == actor.id {
			t.Fatalf("round %d: the game still waits on %s", round, actor.name)
		}
		requireLists(on[actor.id])
		requireLists(on[next.id], tb.id)
	}
}

// ---- refusals ----

func TestWatchingTheUserStreamSignedOutIsRefused(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	e.watchUserWith("nobody", "", "").failed(wantUnauthenticated)
	e.watchUserWith("a stale session", "not-a-session", "").failed(wantUnauthenticated)
}

// A stream counts against the rate limit as one call, whatever it sends.
func TestAUserStreamCountsAsOneCallAgainstTheRateLimit(t *testing.T) {
	t.Parallel()
	e := newStreamEnvLimited(t, api.Limits{
		Calls:             ratelimit.Limit{Burst: 3, Every: time.Hour},
		SignIn:            gameLimit,
		StreamsPerUser:    manyStreams,
		StreamsPerAddress: manyStreams,
	})
	p := e.person("Pia")
	p.create("table")           // one
	first := e.watchUser(p, "") // two
	first.requireList()
	second := e.watchUser(p, "") // three
	second.requireList()

	third := e.watchUser(p, "")
	err := third.expectEnd()
	params := refusedWith(t, err, connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED)
	if n, convErr := strconv.Atoi(params[api.RetryAfterParam]); convErr != nil || n < 1 {
		t.Errorf("retry_after = %q, want whole seconds, at least 1", params[api.RetryAfterParam])
	}
}

// ---- stopping ----

// Closing Config.Stopping ends an open user stream, and a game stream, without
// an error; a user stream opened afterwards is answered SERVICE_UNAVAILABLE.
func TestStoppingTheServerEndsOpenUserStreamsCleanly(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	id, people := e.fullPregame("Lia", "Max")
	users := []*userWatcher{e.watchUser(people[0], ""), e.watchUser(people[1], "")}
	for _, w := range users {
		w.requireList()
	}
	game := e.watch(people[0], id, 0)
	game.nextSnapshot()

	close(e.stopping)
	for _, w := range users {
		if err := w.expectEnd(); err != nil {
			t.Errorf("%s: the stream ended with %v, want no error", w.name, err)
		}
	}
	if err := game.expectEnd(); err != nil {
		t.Errorf("the game stream ended with %v, want no error", err)
	}
	e.watchUser(people[0], "").failed(wantUnavailable)
	// Whatever the caller holds.
	e.watchUser(people[0], "some-token").failed(wantUnavailable)
}

// ---- the database failing ----

// failingWaiting is a game service whose read of the waiting games fails.
type failingWaiting struct {
	api.Games
	err error
}

func (f failingWaiting) WaitingGames(context.Context, engine.PlayerID) ([]storage.GameID, error) {
	return nil, f.err
}

// requireUserStreamLogged requires one line about WatchUser, with the code, at
// the level.
func requireUserStreamLogged(t *testing.T, g *gameEnv, code string, level slog.Level) {
	t.Helper()
	lines := g.logs.about(nommiev1connect.UserServiceWatchUserProcedure)
	if len(lines) != 1 {
		t.Fatalf("%d lines logged about the stream, want 1: %v", len(lines), lines)
	}
	if got := lines[0].attrs["code"]; !strings.Contains(got, code) || lines[0].level != level {
		t.Errorf("logged code %q at %v, want %s at %v", got, lines[0].level, code, level)
	}
}

// A read of the list that ran out of its three seconds ends the stream as a
// timeout.
func TestAUserStreamWhoseReadRanOutOfTimeIsATimeout(t *testing.T) {
	t.Parallel()
	g := envOver(t, failingWaiting{err: fmt.Errorf("listing: %w: %w", liveness.ErrReadTimeout, context.DeadlineExceeded)})
	hana := g.person("Hana")
	g.watchUser(hana, "").failedAfterAccount(failure{connect.CodeDeadlineExceeded, nommiev1.ErrorCode_ERROR_CODE_TIMEOUT, nil})
	requireUserStreamLogged(t, g, "TIMEOUT", slog.LevelWarn)
}

// A user stream that could not reach the database ends as unavailable.
func TestAUserStreamThatCannotReachTheDatabaseIsUnavailable(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "postgres://nobody@" + ln.Addr().String() + "/nothing"
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), gone)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	g := envOver(t, gameservice.New(pool, discard(), nil))
	hana := g.person("Hana")
	g.watchUser(hana, "").failedAfterAccount(wantUnavailable)
	requireUserStreamLogged(t, g, "SERVICE_UNAVAILABLE", slog.LevelWarn)
}
