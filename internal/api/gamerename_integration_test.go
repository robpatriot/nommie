//go:build integration

package api_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

func (g *gameEnv) rename(p *gamer, id, version int64, name string) (int64, error) {
	return gver(p, g.client.RenameGame, &nommiev1.RenameGameRequest{GameId: id, Version: version, Name: name})
}

func (g *gameEnv) mustRename(p *gamer, id int64, name string) int64 {
	g.t.Helper()
	v, err := g.rename(p, id, p.current(id), name)
	if err != nil {
		g.t.Fatalf("%s renaming game %d to %q: %v", p.name, id, name, err)
	}
	return v
}

// The host renames an unstarted game: the answer is the next version,
// GetGame shows the name, and nothing else of the game changes.
func TestTheHostRenamesAPregame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host, guest := g.person("Sam"), g.person("Gus")
	id, _ := host.create("Old")
	gok(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})
	gok(guest, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	before := host.game(id)
	other, _ := guest.create("Other")
	otherBefore := guest.game(other)

	got, err := g.rename(host, id, before.GetVersion(), "New")
	if err != nil {
		t.Fatal(err)
	}
	if got != before.GetVersion()+1 {
		t.Errorf("RenameGame answered version %d, want %d", got, before.GetVersion()+1)
	}
	for _, p := range []*gamer{host, guest} {
		after := p.game(id)
		if after.GetName() != "New" || after.GetVersion() != got {
			t.Errorf("%s sees %q at version %d, want New at %d", p.name, after.GetName(), after.GetVersion(), got)
		}
	}
	// Nothing but the name and the version changed.
	want := host.game(id)
	restored := proto.Clone(want).(*nommiev1.GameSnapshot)
	restored.Name, restored.Version = before.GetName(), before.GetVersion()
	requireSnapshot(t, "the renamed game with its old name and version", restored, before)
	guest.unchanged(other, otherBefore)
}

func TestRenameTrimsAndAppliesTheBlankRule(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")

	g.mustRename(host, id, "  Friday  ")
	if got := host.game(id).GetName(); got != "Friday" {
		t.Errorf("the name is %q, want Friday", got)
	}
	for _, blank := range []string{"", "   ", " \t\n "} {
		g.mustRename(host, id, "Something")
		g.mustRename(host, id, blank)
		if got := host.game(id).GetName(); got != "Sam's game" {
			t.Errorf("blank %q: the name is %q, want Sam's game", blank, got)
		}
	}
}

func TestRenameLengthIsCountedInCharacters(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")

	ok := strings.Repeat("é", 40)
	g.mustRename(host, id, ok)
	if got := host.game(id).GetName(); got != ok {
		t.Errorf("the name is %q, want 40 é", got)
	}
	g.mustRename(host, id, " "+strings.Repeat("x", 40)+" ")

	before := host.game(id)
	for _, long := range []string{strings.Repeat("é", 41), strings.Repeat("x", 41), " " + strings.Repeat("x", 41)} {
		_, err := g.rename(host, id, before.GetVersion(), long)
		refused(t, err, wantInvalid("name"))
	}
	host.unchanged(id, before)
}

func TestRenameToTheNameAlreadyStoredKeepsTheVersion(t *testing.T) {
	t.Parallel()
	g, notifier := newRenameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("")
	before := host.game(id)
	if before.GetName() != "Sam's game" {
		t.Fatalf("the game is named %q, want Sam's game", before.GetName())
	}
	notifier.take()
	for _, name := range []string{"", "  ", "Sam's game"} {
		got, err := g.rename(host, id, before.GetVersion(), name)
		if err != nil {
			t.Fatalf("name %q: %v", name, err)
		}
		if got != before.GetVersion() {
			t.Errorf("name %q: answered version %d, want it unchanged at %d", name, got, before.GetVersion())
		}
	}
	if got := notifier.take(); len(got) != 0 {
		t.Errorf("a rename that changed nothing announced %v", got)
	}
	host.unchanged(id, before)
}

func TestOnlyTheHostMayRename(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host, guest, admin, eve := g.person("Sam"), g.person("Gus"), g.person("Ada"), g.person("Eve")
	admin.makeAdmin()
	id, _ := host.create("Old")
	gok(guest, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})
	before := host.game(id)
	for _, p := range []*gamer{guest, admin, eve} {
		_, err := g.rename(p, id, before.GetVersion(), "Mine")
		refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
	}
	host.unchanged(id, before)
}

// A game in play, abandoned or finished is refused to every caller with
// NOT_IN_PREGAME and the game's phase, before the caller is looked at.
func TestRenameRefusedOnceTheGameHasStarted(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	eve := g.person("Eve")
	before := tb.seats[0].game(tb.id)
	inPlay := wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", phaseOf(before).String())
	for _, p := range []*gamer{tb.seats[0], tb.seats[1], eve} {
		for _, name := range []string{"Mine", "", strings.Repeat("x", 41)} {
			_, err := g.rename(p, tb.id, before.GetVersion(), name)
			refused(t, err, inPlay)
		}
	}
	tb.seats[0].unchanged(tb.id, before)

	// An abandoned game answers the same way.
	for _, p := range tb.seats {
		gok(p, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: p.current(tb.id)})
	}
	after := tb.seats[0].game(tb.id)
	if after.GetAbandoned() == nil {
		t.Fatalf("every human left, and the game is %v", phaseOf(after))
	}
	abandoned := wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", nommiev1.Phase_PHASE_ABANDONED.String())
	for _, p := range []*gamer{tb.seats[0], tb.seats[1], eve} {
		_, err := g.rename(p, tb.id, after.GetVersion(), "Mine")
		refused(t, err, abandoned)
	}
	tb.seats[0].unchanged(tb.id, after)
}

// The order of the checks: the game, the version, the phase, the caller, the
// name.
func TestRenameChecksInOrder(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	long := strings.Repeat("x", 41)
	id, people := g.fullPregame("Sam", "Gus")
	host, guest := people[0], people[1]
	v := host.current(id)
	if v < 2 {
		t.Fatalf("version %d, want at least 2", v)
	}

	_, err := g.rename(guest, missingGameID, 1, long)
	refused(t, err, wantNotFound)
	_, err = g.rename(guest, id, 0, long)
	refused(t, err, wantInvalid("version"))
	_, err = g.rename(guest, id, v-1, long)
	refused(t, err, wantConflict(v-1, v))
	_, err = g.rename(guest, id, v, long)
	refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
	_, err = g.rename(host, id, v, long)
	refused(t, err, wantInvalid("name"))

	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	sv := tb.seats[0].current(tb.id)
	_, err = g.rename(tb.seats[1], tb.id, sv-1, long)
	refused(t, err, wantConflict(sv-1, sv))
	_, err = g.rename(tb.seats[1], tb.id, sv, long)
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME, "phase", phaseOf(tb.seats[0].game(tb.id)).String()))
}

// A version of 0 is refused before the game is looked up, as for every action.
func TestRenameWithNoVersionIsRefusedBeforeTheGameIsLookedUp(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	_, err := g.rename(host, missingGameID, 0, "x")
	refused(t, err, wantInvalid("version"))
}

// A name that holds a control character once trimmed is refused by RenameGame
// and CreateGame; one at the ends is trimmed away and is not.
func TestNamesWithControlCharactersAreRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, _ := host.create("Old")
	before := host.game(id)
	mine := countGamesOf(t, g)
	for _, name := range []string{"a\x00b", "a\tb", "a\nb", "a\x7fb", "\x00"} {
		_, err := g.rename(host, id, before.GetVersion(), name)
		refused(t, err, wantHidden)
		_, err = gcall(host, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name})
		refused(t, err, wantHidden)
	}
	host.unchanged(id, before)
	if got := countGamesOf(t, g); got != mine {
		t.Errorf("refused CreateGame calls left %d games, want %d", got, mine)
	}

	g.mustRename(host, id, "\t\nFriday\r\n")
	if got := host.game(id).GetName(); got != "Friday" {
		t.Errorf("the name is %q, want Friday", got)
	}
	created := gok(host, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: "\tFriday\n"})
	if got := host.game(created.GetGameId()).GetName(); got != "Friday" {
		t.Errorf("the created name is %q, want Friday", got)
	}
}

func countGamesOf(t *testing.T, g *gameEnv) int {
	t.Helper()
	var n int
	if err := g.acc.pool.QueryRow(t.Context(), "SELECT count(*) FROM games").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A rename moves the version, so a call based on the version before it is
// refused as stale.
func TestARenameStalesEarlierVersions(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Sam")
	id, v := host.create("Old")
	g.mustRename(host, id, "New")
	_, err := g.rename(host, id, v, "Newer")
	refused(t, err, wantConflict(v, v+1))
}

// ---- announcements ----

// renameNotifier records each announcement in full.
type renameNotifier struct {
	mu    sync.Mutex
	calls []renameCall
}

type renameCall struct {
	id    storage.GameID
	users []engine.PlayerID
	lobby bool
}

func (a *renameNotifier) GameChanged(_ context.Context, id storage.GameID, users []engine.PlayerID, lobby bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, renameCall{id, users, lobby})
	return nil
}

func (a *renameNotifier) UserChanged(context.Context, engine.PlayerID, bool) error { return nil }

func (a *renameNotifier) WatchGame(storage.GameID) (<-chan struct{}, func()) {
	return nil, func() {}
}

func (a *renameNotifier) WatchUser(engine.PlayerID) (<-chan struct{}, func()) {
	return nil, func() {}
}

func (a *renameNotifier) WatchLobby() (<-chan struct{}, func()) { return nil, func() {} }

func (a *renameNotifier) take() []renameCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	calls := a.calls
	a.calls = nil
	return calls
}

func newRenameEnv(t *testing.T) (*gameEnv, *renameNotifier) {
	t.Helper()
	acc := newAccounts(t, nil)
	notifier := &renameNotifier{}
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

// A rename that changes the name makes one announcement for the game, with the
// lobby's mark set and no users named; one that is refused makes none.
func TestARenameIsAnnouncedOnceForTheLobby(t *testing.T) {
	t.Parallel()
	g, notifier := newRenameEnv(t)
	host, guest := g.person("Sam"), g.person("Gus")
	id, _ := host.create("Old")
	notifier.take()

	g.mustRename(host, id, "New")
	got := notifier.take()
	if len(got) != 1 || got[0].id != storage.GameID(id) || !got[0].lobby || len(got[0].users) != 0 {
		t.Errorf("a rename announced %+v, want one for game %d with the lobby's mark and no users", got, id)
	}

	if _, err := g.rename(guest, id, host.current(id), "Mine"); err == nil {
		t.Fatal("a guest renamed the game")
	}
	if _, err := g.rename(host, id, host.current(id), strings.Repeat("x", 41)); err == nil {
		t.Fatal("a long name was accepted")
	}
	if got := notifier.take(); len(got) != 0 {
		t.Errorf("refused renames announced %+v", got)
	}
}

// A WatchGame stream sends a snapshot with the new name and version, and a
// WatchLobby stream its lists with the new name.
func TestARenameReachesTheStreams(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host, guest, eve := e.person("Sam"), e.person("Gus"), e.person("Eve")
	id, _ := host.create("Old")
	gok(guest, e.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})

	hostGame := e.watch(host, id, 0)
	guestGame := e.watch(guest, id, 0)
	hostGame.nextSnapshot()
	guestGame.nextSnapshot()
	hostLobby := e.watchLobby(host, "")
	hostLobby.requireLobby(games(id), nil, nil)
	eveLobby := e.watchLobby(eve, "")
	eveLobby.requireLobby(nil, games(id), nil)

	v := e.mustRename(host, id, "New")

	for _, w := range []struct {
		p *gamer
		w *watcher
	}{{host, hostGame}, {guest, guestGame}} {
		s := w.w.nextSnapshot()
		if s.GetName() != "New" || s.GetVersion() != v {
			t.Errorf("%s's stream sent %q at version %d, want New at %d", w.p.name, s.GetName(), s.GetVersion(), v)
		}
		requireSnapshot(t, w.p.name, s, w.p.game(id))
	}
	if lists := hostLobby.nextLists(); len(lists.GetMyGames()) != 1 || lists.GetMyGames()[0].GetName() != "New" {
		t.Errorf("the host's lobby lists %v, want the game as New", lists)
	}
	if lists := eveLobby.nextLists(); len(lists.GetGamesToJoin()) != 1 || lists.GetGamesToJoin()[0].GetName() != "New" {
		t.Errorf("a stranger's lobby lists %v, want the game to join as New", lists)
	}
}
