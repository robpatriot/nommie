//go:build integration

package api_test

import (
	"context"
	"errors"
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
