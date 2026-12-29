//go:build integration

package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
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

// requireLists requires each stream's next list to hold exactly the games.
func requireLists(streams []*userWatcher, games ...int64) {
	for _, w := range streams {
		w.t.Helper()
		w.requireList(games...)
	}
}

// ---- the list ----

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
