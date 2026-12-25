//go:build integration

package api_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// An announced notifier records the games announced, and can be made to
// fail. Nothing watches through it.
type announced struct {
	mu    sync.Mutex
	games []storage.GameID
	fail  error
}

func (a *announced) GameChanged(_ context.Context, id storage.GameID, _ []engine.PlayerID, _ bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.games = append(a.games, id)
	return a.fail
}

func (a *announced) UserChanged(context.Context, engine.PlayerID, bool) error {
	return nil
}

func (a *announced) WatchGame(storage.GameID) (<-chan struct{}, func()) {
	return nil, func() {}
}

func (a *announced) WatchUser(engine.PlayerID) (<-chan struct{}, func()) {
	return nil, func() {}
}

func (a *announced) WatchLobby() (<-chan struct{}, func()) {
	return nil, func() {}
}

// take returns the games announced since it was last called.
func (a *announced) take() []storage.GameID {
	a.mu.Lock()
	defer a.mu.Unlock()
	games := a.games
	a.games = nil
	return games
}

func newAnnouncedEnv(t *testing.T) (*gameEnv, *announced) {
	t.Helper()
	acc := newAccounts(t, nil)
	notifier := &announced{}
	logs := &sink{}
	srv := start(t, api.NewHandler(api.Config{
		Log:         slogTo(logs),
		Auth:        acc.svc,
		Accounts:    account.New(acc.pool),
		Games:       gameservice.New(acc.pool, discard(), nil),
		Notifier:    notifier,
		AITurns:     noAITurns{},
		Streams:     uncheckedStreams(),
		StreamReads: liveness.NewPermits(6),
		Limits:      api.Limits{Calls: gameLimit, SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams},
	}))
	base := srv.URL + api.Prefix
	return &gameEnv{
		t:      t,
		acc:    acc,
		base:   base,
		client: nommiev1connect.NewGameServiceClient(srv.Client(), base, compatible()),
		logs:   logs,
	}, notifier
}

// A stream would learn of a change at its next check even if nothing
// announced it, so the stream tests cannot tell an announcement from its
// absence without waiting. These tests look at the announcements themselves.
func TestEachChangeToAGameIsAnnouncedOnce(t *testing.T) {
	t.Parallel()
	g, notifier := newAnnouncedEnv(t)
	host, guest := g.person("Host"), g.person("Guest")

	id, version := host.create("")
	want := []storage.GameID{storage.GameID(id)}
	// Nobody can be watching the game yet, but the lobby lists it.
	if got := notifier.take(); !slices.Equal(got, want) {
		t.Errorf("creating a game announced %v, want %v", got, want)
	}

	joined, err := gcall(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
	if err != nil {
		t.Fatalf("JoinGame: %v", err)
	}
	if got := notifier.take(); !slices.Equal(got, want) {
		t.Errorf("a change to the table announced %v, want %v", got, want)
	}

	ready := &nommiev1.SetReadyRequest{GameId: id, Version: joined.GetVersion(), Ready: true}
	first, err := gcall(guest, g.client.SetReady, ready)
	if err != nil {
		t.Fatalf("SetReady: %v", err)
	}
	notifier.take()
	ready.Version = first.GetVersion()
	if _, err := gcall(guest, g.client.SetReady, ready); err != nil {
		t.Fatalf("SetReady again: %v", err)
	}
	if got := notifier.take(); len(got) != 0 {
		t.Errorf("an action that changed nothing announced %v", got)
	}

	if _, err := gcall(guest, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: first.GetVersion()}); err == nil {
		t.Fatal("a guest deleted the game")
	}
	if got := notifier.take(); len(got) != 0 {
		t.Errorf("a refused action announced %v", got)
	}

	if _, err := gcall(host, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: first.GetVersion()}); err != nil {
		t.Fatalf("DeleteGame: %v", err)
	}
	if got := notifier.take(); !slices.Equal(got, want) {
		t.Errorf("deleting the game announced %v, want %v", got, want)
	}
}

func TestAMoveInTheCardGameIsAnnounced(t *testing.T) {
	t.Parallel()
	g, notifier := newAnnouncedEnv(t)
	table := g.startedTable("North", "East", "South", "West")
	notifier.take()

	for _, p := range table.seats {
		snap := p.game(table.id)
		options := snap.GetBidding().GetOptions()
		if len(options) == 0 {
			continue
		}
		bid := &nommiev1.BidRequest{GameId: table.id, Version: snap.GetVersion(), Tricks: &options[0].Tricks}
		if _, err := gcall(p, g.client.Bid, bid); err != nil {
			t.Fatalf("Bid: %v", err)
		}
		if got, want := notifier.take(), []storage.GameID{storage.GameID(table.id)}; !slices.Equal(got, want) {
			t.Errorf("a bid announced %v, want %v", got, want)
		}
		return
	}
	t.Fatal("nobody at the table was offered a bid")
}

// The change has committed, so a failure to announce it fails nothing.
func TestAFailedAnnouncementDoesNotFailTheCall(t *testing.T) {
	t.Parallel()
	g, notifier := newAnnouncedEnv(t)
	host, guest := g.person("Host"), g.person("Guest")
	id, version := host.create("")
	notifier.mu.Lock()
	notifier.fail = errors.New("the announcement was lost")
	notifier.mu.Unlock()

	joined, err := gcall(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
	if err != nil {
		t.Fatalf("JoinGame failed because its announcement did: %v", err)
	}
	if got := host.current(id); got != joined.GetVersion() || got == version {
		t.Errorf("the game is at version %d; the join answered %d from %d", got, joined.GetVersion(), version)
	}
}
