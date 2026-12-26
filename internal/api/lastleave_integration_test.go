//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

func (p *gamer) leave(id int64) *nommiev1.LeaveGameResponse {
	p.g.t.Helper()
	return gok(p, p.g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: p.current(id)})
}

// othersThan returns the people at the table but one.
func (tb *gameTable) othersThan(one *gamer) []*gamer {
	var out []*gamer
	for _, p := range tb.seats {
		if p != one {
			out = append(out, p)
		}
	}
	return out
}

// The last human playing leaves a watched game: the answer says it is deleted,
// every stream ends saying so, the lists drop it, and every later call answers
// GAME_NOT_FOUND, to those who left earlier too.
func TestTheLastHumanLeavingAStartedGameDeletesIt(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	sid := e.person("Sid")
	last, _ := tb.toAct(tb.seats[0].game(tb.id))
	others := tb.othersThan(last)
	for _, p := range others {
		version := p.current(tb.id)
		res := p.leave(tb.id)
		if res.GetDeleted() || res.GetVersion() != version+1 {
			t.Fatalf("a leave with a human still playing answered %v, want the version %d", res, version+1)
		}
	}
	for _, p := range append([]*gamer{sid, last}, others...) {
		want := p == last
		if got := progressOf(p.game(tb.id)).GetLeaveDeletesGame(); got != want {
			t.Errorf("%s: leave_deletes_game is %v, want %v", p.name, got, want)
		}
	}

	version := last.current(tb.id)
	watching := []*watcher{e.watch(sid, tb.id, 0), e.watch(others[0], tb.id, 0)}
	for _, w := range watching {
		w.snapshotAt(version, nil)
	}
	waiting := e.watchUser(last, "")
	waiting.requireList(tb.id)

	res := last.leave(tb.id)
	if !res.GetDeleted() || res.GetVersion() != 0 {
		t.Errorf("the last leave answered %v, want deleted and version 0", res)
	}
	for _, w := range watching {
		w.expectDeleted()
	}
	waiting.requireList()
	e.watchLobby(sid, "").requireLobby(nil, nil, nil)

	for table, n := range rowsOf(t, e.gameEnv, tb.id) {
		if n != 0 {
			t.Errorf("%d rows remain in %s", n, table)
		}
	}
	for _, p := range append([]*gamer{sid}, tb.seats[:]...) {
		_, err := p.get(tb.id)
		refused(t, err, wantNotFound)
		for _, a := range e.gameActions(last.id) {
			refused(t, a.call(p, tb.id, version), wantNotFound)
		}
	}
	e.watch(others[0], tb.id, 0).failed(wantNotFound)
}

// The leave's one announcement names whoever the game was waiting on and wakes
// the lobby: the person leaving, or nobody when a stand-in was to act.
func TestTheLastLeaveAnnouncesWhomTheGameWaitedOn(t *testing.T) {
	t.Parallel()
	g, notifier := newRecordedEnv(t)
	for _, waitsOnLast := range []bool{true, false} {
		tb := g.startedTable("Ann", "Ben", "Cat", "Don")
		due, _ := tb.toAct(tb.seats[0].game(tb.id))
		others := tb.othersThan(due)
		leavers := append(others, due)
		if !waitsOnLast {
			leavers = append([]*gamer{due}, others...)
		}
		for _, p := range leavers[:3] {
			p.leave(tb.id)
		}
		notifier.take()
		if !leavers[3].leave(tb.id).GetDeleted() {
			t.Fatal("the last leave did not delete the game")
		}
		if waitsOnLast {
			requireAnnounced(t, "the last leave on their own turn", notifier.take(), tb.id, toLobby, due)
		} else {
			requireAnnounced(t, "the last leave on a stand-in's turn", notifier.take(), tb.id, toLobby)
		}
	}
}

// An admin leaving their own game as its last human is an ordinary leave, and
// writes nothing to the audit log.
func TestAnAdminsOwnLastLeaveWritesNoAuditEntry(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	id, version := root.create("table")
	for range 3 {
		version = gok(root, g.client.AddAI, &nommiev1.AddAIRequest{
			GameId: id, Version: version,
			Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG,
		}).GetVersion()
	}
	gok(root, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: root.current(id), Ready: true})
	gok(root, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: root.current(id)})

	if !root.leave(id).GetDeleted() {
		t.Fatal("the last leave did not delete the game")
	}
	requireGone(t, g, id, root)
	root.requireAuditCount(0)
}
