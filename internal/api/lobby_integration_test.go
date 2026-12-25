//go:build integration

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
)

// ---- reading a lobby stream ----

// lobbyWatcher is an open WatchLobby, read by the test one message at a
// time.
type lobbyWatcher struct {
	t      *testing.T
	name   string
	msgs   chan *nommiev1.WatchLobbyResponse
	done   chan struct{}
	header http.Header
	// err is what the stream ended with; read it once msgs is closed.
	err error
}

func (g *gameEnv) watchLobby(p *gamer, lastToken string) *lobbyWatcher {
	g.t.Helper()
	return g.watchLobbyWith(p.name, p.token, lastToken)
}

// watchLobbyWith opens a stream. An empty session token sends no session.
func (g *gameEnv) watchLobbyWith(name, session, lastToken string) *lobbyWatcher {
	g.t.Helper()
	hc := &http.Client{}
	g.t.Cleanup(hc.CloseIdleConnections)
	client := nommiev1connect.NewLobbyServiceClient(hc, g.base, compatible())
	ctx, cancel := context.WithCancel(g.t.Context())
	w := &lobbyWatcher{
		t: g.t, name: name,
		msgs: make(chan *nommiev1.WatchLobbyResponse, 1<<10),
		done: make(chan struct{}),
	}
	req := connect.NewRequest(&nommiev1.WatchLobbyRequest{LastToken: lastToken})
	if session != "" {
		req.Header().Set("Cookie", sessionCookie+"="+session)
	}
	go func() {
		defer close(w.done)
		defer close(w.msgs)
		stream, err := client.WatchLobby(ctx, req)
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

func (w *lobbyWatcher) next() *nommiev1.WatchLobbyResponse {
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

// nextLists returns the next lists, passing over heartbeats.
func (w *lobbyWatcher) nextLists() *nommiev1.LobbyLists {
	w.t.Helper()
	for {
		m := w.next()
		switch {
		case m.GetLists() != nil:
			if m.GetLists().GetToken() == "" {
				w.t.Errorf("%s: lists with an empty token", w.name)
			}
			return m.GetLists()
		case m.GetHeartbeat() != nil:
		default:
			w.t.Fatalf("%s: lists were due, got %v", w.name, m)
		}
	}
}

func gameIDs(games []*nommiev1.LobbyGame) []int64 {
	ids := make([]int64, len(games))
	for i, g := range games {
		ids[i] = g.GetGameId()
	}
	return ids
}

// holds reports whether the lists hold exactly the games given, in order.
func holds(lists *nommiev1.LobbyLists, mine, join, watch []int64) bool {
	same := func(got []*nommiev1.LobbyGame, want []int64) bool {
		return slices.Equal(gameIDs(got), want) || (len(got) == 0 && len(want) == 0)
	}
	return same(lists.GetMyGames(), mine) && same(lists.GetGamesToJoin(), join) && same(lists.GetGamesToWatch(), watch)
}

// requireLobby requires the next lists to hold exactly the games given, in
// order, and returns them.
func (w *lobbyWatcher) requireLobby(mine, join, watch []int64) *nommiev1.LobbyLists {
	w.t.Helper()
	lists := w.nextLists()
	if !holds(lists, mine, join, watch) {
		w.t.Errorf("%s: the lists are mine %v, to join %v, to watch %v; want %v, %v, %v", w.name,
			gameIDs(lists.GetMyGames()), gameIDs(lists.GetGamesToJoin()), gameIDs(lists.GetGamesToWatch()),
			mine, join, watch)
	}
	return lists
}

// until passes over lists until they hold exactly the games given. Changes
// made close together are read together, so the lists of a moment between
// them may or may not be sent.
func (w *lobbyWatcher) until(mine, join, watch []int64) *nommiev1.LobbyLists {
	w.t.Helper()
	for {
		if lists := w.nextLists(); holds(lists, mine, join, watch) {
			return lists
		}
	}
}

func (w *lobbyWatcher) expectEnd() error {
	w.t.Helper()
	select {
	case m, ok := <-w.msgs:
		if ok {
			w.t.Fatalf("%s: the stream sent %v where its end was due", w.name, m)
		}
		return w.err
	case <-w.t.Context().Done():
		w.t.Fatalf("%s: the test ended while waiting for the stream to end", w.name)
	}
	return nil
}

func (w *lobbyWatcher) failed(want failure) {
	w.t.Helper()
	err := w.expectEnd()
	requireFailure(w.t, err, w.header, want)
}

func games(v ...int64) []int64 { return v }

// ---- the lists ----

// The lobby's lists are divided for each person, and each entry carries the
// game's name, its host and its four seats with the names on them. Only a
// game to join says how to join it.
func TestTheLobbyIsDividedForEachPerson(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host, guest := e.person("Hana"), e.person("Gus")
	id, _ := host.create("Friday table")

	mine := e.watchLobby(host, "").requireLobby(games(id), nil, nil)
	toJoin := e.watchLobby(guest, "").requireLobby(nil, games(id), nil)

	entry := toJoin.GetGamesToJoin()[0]
	if entry.GetName() != "Friday table" || entry.GetStarted() || entry.GetHostUserId() != host.id {
		t.Errorf("the entry is %v", entry)
	}
	if got := entry.GetJoin(); got != nommiev1.JoinOption_JOIN_OPTION_FREE_SEAT {
		t.Errorf("a game with free seats offers %v", got)
	}
	seats := entry.GetSeats()
	if len(seats) != 4 {
		t.Fatalf("the entry has %d seats, want 4", len(seats))
	}
	if h := seats[0].GetHuman(); h.GetUserId() != host.id || h.GetDisplayName() != "Hana" {
		t.Errorf("the first seat is %v, want Hana", seats[0])
	}
	for i, seat := range seats[1:] {
		if seat.GetKind() != nil {
			t.Errorf("seat %d is %v, want it free", i+2, seat)
		}
	}
	if got := mine.GetMyGames()[0].GetJoin(); got != nommiev1.JoinOption_JOIN_OPTION_UNSPECIFIED {
		t.Errorf("a game in my games has the join option %v, want it unspecified", got)
	}
}

// A change made through one server reaches a lobby held by another: a game
// created, joined, started, left part-way and deleted moves between each
// person's lists.
func TestAChangeThroughOneServerReachesALobbyHeldByAnother(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	people := []*gamer{e.person("Ann"), e.person("Ben"), e.person("Cat"), e.person("Don")}
	outsider := e.person("Out")

	// Each lobby is on the other server from the calls that change things.
	host := other.watchLobby(people[0].through(other), "")
	host.requireLobby(nil, nil, nil)
	out := other.watchLobby(outsider.through(other), "")
	out.requireLobby(nil, nil, nil)

	id, _ := people[0].create("table")
	host.until(games(id), nil, nil)
	out.until(nil, games(id), nil)

	for _, p := range people[1:] {
		join(p, id)
	}
	// Full of humans: nobody else may join it.
	out.until(nil, nil, nil)

	readyAll(id, people)
	startPregame(id, people)
	if lists := out.until(nil, nil, games(id)); !lists.GetGamesToWatch()[0].GetStarted() {
		t.Error("a game in progress is listed as not started")
	}

	// A leave keeps the game in the leaver's own list: they may take the
	// seat back. Their seat now shows an AI playing for them.
	leaver := e.watchLobby(people[1], "")
	leaver.requireLobby(games(id), nil, nil)
	gok(people[1], e.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: people[1].current(id)})
	lists := leaver.nextLists()
	if ai := lists.GetMyGames()[0].GetSeats()[1].GetAi(); ai.GetOriginal().GetUserId() != people[1].id {
		t.Errorf("the leaver's seat is %v, want an AI playing for them", lists.GetMyGames()[0].GetSeats()[1])
	}

	gok(people[0], e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: people[0].current(id)})
	for _, w := range []*lobbyWatcher{host, out, leaver} {
		w.until(nil, nil, nil)
	}
}

// A stream opened with the token of the lists as they stand opens with a
// heartbeat, and no lists until they change.
func TestALobbyOpenedWithTheCurrentTokenOpensWithAHeartbeat(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host, guest := e.person("Hana"), e.person("Gus")
	id, _ := host.create("table")
	token := e.watchLobby(guest, "").requireLobby(nil, games(id), nil).GetToken()

	again := e.watchLobby(guest, token)
	if m := again.next(); m.GetHeartbeat().GetToken() != token {
		t.Fatalf("a stream opened with the current token began with %v, want a heartbeat with it", m)
	}
	join(guest, id)
	again.until(games(id), nil, nil)
}

// ---- refusals and stopping ----

func TestWatchingTheLobbySignedOutIsRefused(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	e.watchLobbyWith("nobody", "", "").failed(wantUnauthenticated)
	e.watchLobbyWith("a stale session", "not-a-session", "").failed(wantUnauthenticated)
}

// Closing Config.Stopping ends an open lobby stream without an error, and
// one opened afterwards is answered SERVICE_UNAVAILABLE.
func TestStoppingTheServerEndsOpenLobbyStreamsCleanly(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	p := e.person("Lia")
	w := e.watchLobby(p, "")
	w.requireLobby(nil, nil, nil)

	close(e.stopping)
	if err := w.expectEnd(); err != nil {
		t.Errorf("the stream ended with %v, want no error", err)
	}
	e.watchLobby(p, "").failed(wantUnavailable)
}

// ---- the database failing ----

// A lobby whose read could not reach the database ends as unavailable, and
// is logged as such.
func TestALobbyThatCannotReachTheDatabaseIsUnavailable(t *testing.T) {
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

	acc := newAccounts(t, nil)
	logs := &sink{}
	notifier := &announced{}
	reads := liveness.NewPermits(6)
	lobby := lobbystream.New(gameservice.New(pool, discard(), nil), notifier, reads, nil, discard())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		lobby.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	srv := start(t, api.NewHandler(api.Config{
		Log:         slogTo(logs),
		Auth:        acc.svc,
		Accounts:    account.New(acc.pool),
		Games:       gameservice.New(acc.pool, discard(), nil),
		Notifier:    notifier,
		AITurns:     noAITurns{},
		Lobby:       lobby,
		Streams:     uncheckedStreams(),
		StreamReads: reads,
		Limits:      api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	}))
	g := &gameEnv{t: t, acc: acc, base: srv.URL + api.Prefix, logs: logs}

	g.watchLobby(g.person("Hana"), "").failed(wantUnavailable)
	lines := logs.about(nommiev1connect.LobbyServiceWatchLobbyProcedure)
	if len(lines) != 1 {
		t.Fatalf("%d lines logged about the stream, want 1: %v", len(lines), lines)
	}
	if got := lines[0].attrs["code"]; !strings.Contains(got, "SERVICE_UNAVAILABLE") || lines[0].level != slog.LevelWarn {
		t.Errorf("logged code %q at %v, want SERVICE_UNAVAILABLE at %v", got, lines[0].level, slog.LevelWarn)
	}
}
