//go:build integration

package api_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

var (
	wantLocked    = wantDenied(nommiev1.ErrorCode_ERROR_CODE_GAME_LOCKED)
	wantWrongCode = wantDenied(nommiev1.ErrorCode_ERROR_CODE_WRONG_JOIN_CODE)
)

// createLocked has the person create a locked game and returns it with the
// code its snapshot gives them.
func (p *gamer) createLocked(name string) (id int64, code string) {
	p.g.t.Helper()
	id = gok(p, p.g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name, Locked: true}).GetGameId()
	code = p.game(id).GetJoinCode()
	if len(code) != 4 {
		p.g.t.Fatalf("the creator of a locked game is shown the code %q, want four characters", code)
	}
	return id, code
}

func (p *gamer) enter(id int64, code string) error {
	_, err := gcall(p, p.g.client.EnterGame, &nommiev1.EnterGameRequest{GameId: id, Code: code})
	return err
}

func (p *gamer) mustEnter(id int64, code string) {
	p.g.t.Helper()
	gok(p, p.g.client.EnterGame, &nommiev1.EnterGameRequest{GameId: id, Code: code})
}

// wrongFor returns a code of the right form that is not the one given.
func wrongFor(code string) string {
	if strings.HasSuffix(code, "A") {
		return code[:3] + "B"
	}
	return code[:3] + "A"
}

// requireNoCode requires the refusal to hold none of the codes.
func requireNoCode(t *testing.T, err error, codes ...string) {
	t.Helper()
	for _, code := range codes {
		if err != nil && strings.Contains(err.Error(), code) {
			t.Errorf("the error holds a code: %v", err)
		}
	}
}

func (g *gameEnv) revokeAdmin(p *gamer) {
	g.t.Helper()
	err := pgx.BeginFunc(g.t.Context(), g.acc.pool, func(tx pgx.Tx) error {
		return storage.SetUserAdmin(g.t.Context(), tx, engine.PlayerID(p.id), false)
	})
	if err != nil {
		g.t.Fatal(err)
	}
}

// Every call that opens a game or takes a seat in it is refused to a person
// who has not given the code, and allowed once they have.
func TestALockedGameIsOpenToThoseWhoGiveItsCode(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, sid := g.person("Hana"), g.person("Sid")
	id, code := hana.createLocked("table")
	before := hana.game(id)
	v := before.GetVersion()

	_, err := sid.get(id)
	refused(t, err, wantLocked)
	requireNoCode(t, err, code)
	_, err = gcall(sid, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})
	refused(t, err, wantLocked)
	requireNoCode(t, err, code)

	for _, typed := range []string{"", wrongFor(code)} {
		err := sid.enter(id, typed)
		refused(t, err, wantWrongCode)
		requireNoCode(t, err, code)
		_, err = sid.get(id)
		refused(t, err, wantLocked)
	}
	hana.unchanged(id, before)

	sid.mustEnter(id, " "+strings.ToLower(code[:2])+"\t"+strings.ToLower(code[2:])+"\n")
	snap := sid.game(id)
	if snap.GetJoinCode() != "" {
		t.Errorf("a person with no seat is shown the code %q", snap.GetJoinCode())
	}
	hana.unchanged(id, before)
	gok(sid, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})
	if got := sid.game(id).GetJoinCode(); got != code {
		t.Errorf("a seated guest is shown %q, want %q", got, code)
	}
}

// A missing version, a missing game and a stale version are refused before
// the lock is looked at; the rules and the limit on live games after it.
func TestTheOrderOfTheRefusalsOfASeatInALockedGame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	sid, busy := g.person("Sid"), g.person("Bea")
	createGames(busy, 20)

	// seats returns the two calls that take a seat.
	seats := func(p *gamer, id, version int64) map[string]error {
		_, join := gcall(p, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
		_, take := gcall(p, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: id, Version: version})
		return map[string]error{"JoinGame": join, "TakeAISeat": take}
	}
	all := func(p *gamer, id, version int64, want failure) {
		t.Helper()
		for name, err := range seats(p, id, version) {
			t.Run(name+" "+want.code.String()+" of game "+strconv.FormatInt(id, 10), func(t *testing.T) {
				refused(t, err, want)
			})
		}
	}

	// A game with a free seat: by the rules TakeAISeat is refused.
	hana := g.person("Hana")
	open, openCode := hana.createLocked("free seats")
	v := hana.current(open)
	all(sid, open, 0, wantInvalid("version"))
	all(sid, open, v+1, wantConflict(v+1, v))
	all(sid, missingGameID, 1, wantNotFound)
	all(sid, open, v, wantLocked)
	all(busy, open, v, wantLocked)

	// Four people: by the rules the game is full.
	people := []*gamer{g.person("Ann"), g.person("Ben"), g.person("Cat"), g.person("Don")}
	full, fullCode := people[0].createLocked("full")
	for _, p := range people[1:] {
		p.mustEnter(full, fullCode)
		join(p, full)
	}
	fv := people[0].current(full)
	all(sid, full, fv, wantLocked)
	sid.mustEnter(full, fullCode)
	all(sid, full, fv, wantRule(nommiev1.ErrorCode_ERROR_CODE_GAME_FULL))

	// A started game: by the rules no seat is taken.
	readyAll(full, people)
	startPregame(full, people)
	late := g.person("Lou")
	for _, err := range seats(late, full, people[0].current(full)) {
		refused(t, err, wantLocked)
	}

	// Once in, the limit and the rules answer as for any game.
	busy.mustEnter(open, openCode)
	_, err := gcall(busy, c.JoinGame, &nommiev1.JoinGameRequest{GameId: open, Version: v})
	refused(t, err, wantTooManyGames)
	sid.mustEnter(open, openCode)
	_, err = gcall(sid, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: open, Version: v})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_FREE_SEAT_AVAILABLE))

	// And an AI player's seat is taken once no seat is free.
	for range 3 {
		v = gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: open, Version: v,
			Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG}).GetVersion()
	}
	gok(sid, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: open, Version: v})
}

func TestEnteringAGameThatIsOpenToTheCallerAlready(t *testing.T) {
	t.Parallel()
	g, notifier := newAnnouncedEnv(t)
	hana, sid, root := g.person("Hana"), g.person("Sid"), g.person("Root")
	root.makeAdmin()

	open, _ := hana.create("open")
	locked, code := hana.createLocked("locked")
	openBefore, lockedBefore := hana.game(open), hana.game(locked)
	notifier.take()

	for _, typed := range []string{"", "nonsense", code} {
		sid.mustEnter(open, typed)
		hana.mustEnter(locked, typed)
		root.mustEnter(locked, typed)
		refused(t, sid.enter(missingGameID, typed), wantNotFound)
	}
	// And by one who is not in yet: refused, then let in.
	refused(t, sid.enter(locked, wrongFor(code)), wantWrongCode)
	sid.mustEnter(locked, code)

	hana.unchanged(open, openBefore)
	hana.unchanged(locked, lockedBefore)
	if got := notifier.take(); len(got) != 0 {
		t.Errorf("EnterGame announced %v", got)
	}
	g.revokeAdmin(root)
	_, err := root.get(locked)
	refused(t, err, wantLocked)
}

// Entering leaves the lobby's lists as they were.
func TestEnteringChangesNoLobbyList(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	hana, sid := e.person("Hana"), e.person("Sid")
	id, code := hana.createLocked("table")
	token := e.watchLobby(sid, "").requireLobby(nil, games(id), nil).GetToken()
	sid.mustEnter(id, code)
	if m := e.watchLobby(sid, token).next(); m.GetHeartbeat() == nil {
		t.Errorf("after entering, a lobby opened with the earlier token began with %v, want a heartbeat", m)
	}
}

func TestAnEntryHoldsOnAnotherSession(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana := g.person("Hana")
	sid := g.person("Sid")
	n := strconv.Itoa(g.people)
	id, code := hana.createLocked("table")
	sid.mustEnter(id, code)

	token, user := g.acc.signIn("sub-"+n, "person"+n+"@example.test", "Sid")
	if int64(user.ID) != sid.id || token == sid.token {
		t.Fatalf("signing in again gave user %d and the same session %v", user.ID, token == sid.token)
	}
	phone := &gamer{g: g, id: sid.id, name: "Sid on a phone", token: token}
	phone.game(id)
}

func TestTheSnapshotOfALockedGameHoldsItsCodeForTheSeatedAlone(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, ben, sid, root := g.person("Hana"), g.person("Ben"), g.person("Sid"), g.person("Root")
	root.makeAdmin()
	id, code := hana.createLocked("table")
	for _, p := range []*gamer{ben, sid} {
		p.mustEnter(id, code)
	}
	join(ben, id)

	check := func(phase string, seated, others []*gamer) {
		t.Helper()
		for _, p := range seated {
			if got := p.game(id).GetJoinCode(); got != code {
				t.Errorf("%s: %s is shown %q, want %q", phase, p.name, got, code)
			}
		}
		for _, p := range others {
			snap := p.game(id)
			if snap.GetJoinCode() != "" || strings.Contains(snap.String(), code) {
				t.Errorf("%s: %s, who plays no seat, is sent the code: %v", phase, p.name, snap)
			}
		}
	}
	check("pregame", []*gamer{hana, ben}, []*gamer{sid, root})
	for range 2 {
		gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: hana.current(id),
			Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG})
	}
	readyAll(id, []*gamer{hana, ben})
	gok(hana, c.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: hana.current(id)})
	check("in play", []*gamer{hana, ben}, []*gamer{sid, root})
	gok(ben, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: ben.current(id)})
	check("after a leave", []*gamer{hana}, []*gamer{ben, sid, root})

	storagetest.Advance(t, g.acc.pool, storage.GameID(id), time.Now(), storagetest.Finished)
	check("finished", nil, []*gamer{hana, ben, sid, root})
	_, err := g.person("Eve").get(id)
	refused(t, err, wantLocked)
}

func TestNoLogLineHoldsACode(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, ben, sid := g.person("Hana"), g.person("Ben"), g.person("Sid")
	id, code := hana.createLocked("table")
	_, err := sid.get(id)
	refused(t, err, wantLocked)
	refused(t, sid.enter(id, wrongFor(code)), wantWrongCode)
	ben.mustEnter(id, code)
	join(ben, id)
	gok(hana, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: hana.current(id), UserId: ben.id})
	next := hana.game(id).GetJoinCode()
	old := ben.enter(id, code)
	refused(t, old, wantWrongCode)
	requireNoCode(t, old, code, next)

	lines := g.logs.all()
	if len(lines) == 0 {
		t.Fatal("nothing was logged, so nothing was checked")
	}
	for _, l := range lines {
		for _, secret := range []string{code, next} {
			if strings.Contains(l.text(), secret) {
				t.Errorf("a log line holds a code: %s", l.text())
			}
		}
	}
}

func TestRemovingAPersonFromALockedGame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, ben, sid := g.person("Hana"), g.person("Ben"), g.person("Sid")
	id, code := hana.createLocked("table")
	ben.mustEnter(id, code)
	join(ben, id)
	sid.mustEnter(id, code)

	gok(hana, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: hana.current(id), UserId: ben.id})
	next := hana.game(id).GetJoinCode()
	if next == code || len(next) != 4 {
		t.Fatalf("after a removal the code is %q, was %q", next, code)
	}
	v := hana.current(id)

	_, err := ben.get(id)
	refused(t, err, wantLocked)
	_, err = gcall(ben, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})
	refused(t, err, wantLocked)
	_, err = gcall(ben, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: id, Version: v})
	refused(t, err, wantLocked)
	refused(t, ben.enter(id, code), wantWrongCode)
	sid.game(id)

	ben.mustEnter(id, next)
	ben.game(id)
	join(ben, id)
}

// A removal that is refused changes neither the code nor anyone's entry.
func TestARefusedRemovalKeepsTheCode(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, ben, sid := g.person("Hana"), g.person("Ben"), g.person("Sid")
	id, code := hana.createLocked("table")
	ben.mustEnter(id, code)
	join(ben, id)
	sid.mustEnter(id, code)
	before := hana.game(id)
	v := before.GetVersion()

	remove := func(by *gamer, version, victim int64) error {
		_, err := gcall(by, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: version, UserId: victim})
		return err
	}
	refused(t, remove(ben, v, hana.id), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
	refused(t, remove(hana, v, hana.id), wantRule(nommiev1.ErrorCode_ERROR_CODE_CANNOT_REMOVE_SELF))
	refused(t, remove(hana, v, sid.id), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED, "user_id", strconv.FormatInt(sid.id, 10)))
	refused(t, remove(hana, v-1, ben.id), wantConflict(v-1, v))
	hana.unchanged(id, before)
	sid.game(id)
	ben.game(id)
}

func TestTheLobbyListsLockedGamesAsItListsOthers(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	toJoin, _ := e.person("Hana").createLocked("locked to join")
	open, _ := e.person("Ines").create("open to join")

	people := []*gamer{e.person("Ann"), e.person("Ben"), e.person("Cat"), e.person("Don")}
	started, code := people[0].createLocked("in progress")
	for _, p := range people[1:] {
		p.mustEnter(started, code)
		join(p, started)
	}
	readyAll(started, people)
	startPregame(started, people)

	caller := e.person("Gus")
	own, ownCode := caller.createLocked("own")

	lists := e.watchLobby(caller, "").requireLobby(games(own), games(open, toJoin), games(started))
	locked := map[int64]bool{}
	for _, list := range [][]*nommiev1.LobbyGame{lists.GetMyGames(), lists.GetGamesToJoin(), lists.GetGamesToWatch()} {
		for _, game := range list {
			locked[game.GetGameId()] = game.GetLocked()
		}
	}
	for id, want := range map[int64]bool{own: true, toJoin: true, open: false, started: true} {
		if locked[id] != want {
			t.Errorf("game %d is listed with locked %v, want %v", id, locked[id], want)
		}
	}
	if got := lists.GetGamesToJoinTotal(); got != 2 {
		t.Errorf("games_to_join_total is %d, want 2", got)
	}
	if got := lists.GetGamesToWatchTotal(); got != 1 {
		t.Errorf("games_to_watch_total is %d, want 1", got)
	}
	if got := lists.GetFreeSeatsTotal(); got != 6 {
		t.Errorf("free_seats_total is %d, want 6", got)
	}
	for _, secret := range []string{code, ownCode} {
		if strings.Contains(lists.String(), secret) {
			t.Errorf("the lobby's lists hold a code: %v", lists)
		}
	}
}
