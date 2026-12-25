//go:build integration

package api_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// A stream finds any change by itself at its next check, so the stream tests
// cannot tell a missing announcement of a user from a present one without
// waiting. These tests look at the announcements themselves: the users each
// names, and whether it wakes the lobby.

// announcement is one call of GameChanged.
type announcement struct {
	game  storage.GameID
	users []int64
	lobby bool
}

// recorded is a notifier that records what is announced. Nothing watches
// through it.
type recorded struct {
	mu        sync.Mutex
	calls     []announcement
	userCalls []userAnnouncement
}

func (r *recorded) GameChanged(_ context.Context, id storage.GameID, waited []engine.PlayerID, lobby bool) error {
	users := make([]int64, 0, len(waited))
	for _, w := range waited {
		users = append(users, int64(w))
	}
	// Who is named is a set: the order and a repeated name carry nothing.
	slices.Sort(users)
	users = slices.Compact(users)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, announcement{game: id, users: users, lobby: lobby})
	return nil
}

// userAnnouncement is one call of UserChanged.
type userAnnouncement struct {
	user  int64
	lobby bool
}

func (r *recorded) UserChanged(_ context.Context, id engine.PlayerID, lobby bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.userCalls = append(r.userCalls, userAnnouncement{user: int64(id), lobby: lobby})
	return nil
}

// takeUsers returns the announcements that a user changed made since it was
// last called.
func (r *recorded) takeUsers() []userAnnouncement {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.userCalls
	r.userCalls = nil
	return calls
}

func (r *recorded) WatchGame(storage.GameID) (<-chan struct{}, func()) { return nil, func() {} }

func (r *recorded) WatchUser(engine.PlayerID) (<-chan struct{}, func()) { return nil, func() {} }

// take returns the announcements made since it was last called.
func (r *recorded) take() []announcement {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls
	r.calls = nil
	return calls
}

func newRecordedEnv(t *testing.T) (*gameEnv, *recorded) {
	t.Helper()
	acc := newAccounts(t, nil)
	notifier := &recorded{}
	logs := &sink{}
	srv := start(t, api.NewHandler(api.Config{
		Log:         slogTo(logs),
		Auth:        acc.svc,
		Accounts:    account.New(acc.pool),
		Admin:       admin.New(acc.pool),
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

// The lobby's mark on an announcement.
const (
	toLobby  = true
	notLobby = false
)

// requireAnnounced requires that exactly one announcement was made, of the
// game, naming exactly the people and waking the lobby or not as said.
func requireAnnounced(t *testing.T, what string, got []announcement, game int64, lobby bool, people ...*gamer) {
	t.Helper()
	want := make([]int64, 0, len(people))
	for _, p := range people {
		want = append(want, p.id)
	}
	slices.Sort(want)
	want = slices.Compact(want)
	if len(got) != 1 {
		t.Errorf("%s made %d announcements %v, want one of game %d naming %v", what, len(got), got, game, want)
		return
	}
	if got[0].game != storage.GameID(game) || !slices.Equal(got[0].users, want) {
		t.Errorf("%s announced game %d naming %v, want game %d naming %v", what, got[0].game, got[0].users, game, want)
	}
	if got[0].lobby != lobby {
		t.Errorf("%s announced with the lobby's mark %v, want %v", what, got[0].lobby, lobby)
	}
}

func requireNothingAnnounced(t *testing.T, what string, got []announcement) {
	t.Helper()
	if len(got) != 0 {
		t.Errorf("%s announced %v, want nothing", what, got)
	}
}

func ready(p *gamer, id int64) *nommiev1.SetReadyResponse {
	p.g.t.Helper()
	return gok(p, p.g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: p.current(id), Ready: true})
}

func join(p *gamer, id int64) {
	p.g.t.Helper()
	gok(p, p.g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: p.current(id)})
}

// Creating a game is announced for the lobby alone: nobody can be watching
// the game yet, and an unstarted game waits on nobody.
func TestCreatingAGameIsAnnouncedToTheLobby(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")
	requireAnnounced(t, "creating a game", notifier.take(), id, toLobby)
}

// Every change that leaves a game in its pregame is announced for the game's
// own stream and names no user. A ready mark, which the lobby does not show,
// leaves the lobby alone.
func TestAChangeThatLeavesAGameInItsPregameNamesNoUser(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host, a, b, c := g.person("Hana"), g.person("Amy"), g.person("Bo"), g.person("Cy")
	id, _ := host.create("table")
	notifier.take()

	join(a, id)
	requireAnnounced(t, "the first join", notifier.take(), id, toLobby)
	join(b, id)
	requireAnnounced(t, "the second join", notifier.take(), id, toLobby)
	join(c, id)
	requireAnnounced(t, "the third join", notifier.take(), id, toLobby)

	ready(host, id)
	requireAnnounced(t, "the first being ready", notifier.take(), id, notLobby)
	ready(a, id)
	requireAnnounced(t, "the second being ready", notifier.take(), id, notLobby)
	ready(b, id)
	requireAnnounced(t, "the third being ready", notifier.take(), id, notLobby)
	// Every seat taken and every human ready: the unstarted game still waits on
	// nobody.
	ready(c, id)
	requireAnnounced(t, "the last being ready in a full unstarted game", notifier.take(), id, notLobby)
}

// Starting a game names the human who must bid first, and nobody else.
func TestStartingAGameNamesTheFirstBidder(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	id, seats := g.fullPregame("Hana", "Amy", "Bo", "Cy")
	for _, p := range seats {
		ready(p, id)
	}
	notifier.take()

	host := seats[0]
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	snap := host.game(id)
	due := seats[roundOf(snap).GetToAct()-1]
	requireAnnounced(t, "starting the game", notifier.take(), id, toLobby, due)
}

// A guest leaving an unstarted game is announced naming no user.
func TestALeaveThatLeavesThePregameNamesNoUser(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host, guest := g.person("Hana"), g.person("Gus")
	id, _ := host.create("table")
	join(guest, id)
	notifier.take()

	gok(guest, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: guest.current(id)})
	requireAnnounced(t, "a guest leaving", notifier.take(), id, toLobby)
}

// A leave that deletes the unstarted game is announced naming nobody.
func TestALeaveThatDeletesAPregameNamesNoUser(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host := g.person("Hana")
	id, version := host.create("table")
	notifier.take()

	res := gok(host, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: version})
	if res.GetVersion() != 0 {
		t.Fatalf("the last person leaving is answered version %d, want 0 for a deleted game", res.GetVersion())
	}
	requireAnnounced(t, "the last person leaving", notifier.take(), id, toLobby)
}

// An action that changes nothing, and one that is refused, announces nothing.
func TestAnActionThatChangesNothingAnnouncesNoUser(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	host, guest := g.person("Hana"), g.person("Gus")
	id, _ := host.create("table")
	join(guest, id)
	version := ready(guest, id).GetVersion()
	notifier.take()

	again := gok(guest, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: version, Ready: true})
	if again.GetVersion() != version {
		t.Fatalf("marking ready twice moved version %d to %d", version, again.GetVersion())
	}
	requireNothingAnnounced(t, "an action that changed nothing", notifier.take())

	if _, err := gcall(guest, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: version}); err == nil {
		t.Fatal("a guest deleted the game")
	}
	requireNothingAnnounced(t, "a refused action", notifier.take())
}

// A move names the player who made it, whom the game waited on, and the human
// now due, and nobody else: through the bidding, the choice of trump and the
// first card. None of them wakes the lobby.
func TestAMoveNamesThePlayerWhoMadeItAndTheOneNowDue(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	tb := g.startedTable("North", "East", "South", "West")
	notifier.take()

	snap := tb.seats[0].game(tb.id)
	for move := range 4 + 1 + 1 {
		actor, own := tb.toAct(snap)
		tb.move(actor, own, 0)
		snap = actor.game(tb.id)
		due, _ := tb.toAct(snap)
		requireAnnounced(t, "a move by "+actor.name, notifier.take(), tb.id, notLobby, actor, due)
		// The first three bids pass the turn on.
		if due == actor && move < 3 {
			t.Fatalf("after %s bid, the game still waits on them", actor.name)
		}
	}
}

// The host's delete of an unstarted game names nobody; of a game being played,
// those it was waiting on.
func TestADeleteNamesThoseTheGameWasWaitingOn(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)

	id, people := g.fullPregame("Hana", "Amy", "Bo")
	ready(people[0], id)
	ready(people[1], id)
	notifier.take()
	gok(people[0], g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: people[0].current(id)})
	requireAnnounced(t, "deleting an unstarted game", notifier.take(), id, toLobby)

	tb := g.startedTable("North", "East", "South", "West")
	due, _ := tb.toAct(tb.seats[0].game(tb.id))
	notifier.take()
	gok(tb.seats[0], g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: tb.seats[0].current(tb.id)})
	requireAnnounced(t, "deleting a game being played", notifier.take(), tb.id, toLobby, due)
}
