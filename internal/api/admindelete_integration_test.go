//go:build integration

package api_test

import (
	"maps"
	"testing"
	"time"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// requireGone requires every call about the game to answer GAME_NOT_FOUND for
// each of the people, and no row of it to remain.
func requireGone(t *testing.T, g *gameEnv, id int64, people ...*gamer) {
	t.Helper()
	for _, p := range people {
		_, err := p.get(id)
		refused(t, err, wantNotFound)
		_, err = gcall(p, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: 1})
		refused(t, err, wantNotFound)
		_, err = gcall(p, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 1})
		refused(t, err, wantNotFound)
		_, err = gcall(p, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: 1})
		refused(t, err, wantNotFound)
		_, err = gcall(p, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: 1, Ready: true})
		refused(t, err, wantNotFound)
	}
	for table, n := range storedRows(t, g.acc.pool, id) {
		// The audit entry of the deletion names the game and is meant to stay.
		if n != 0 && table != "admin_audit" {
			t.Errorf("%d rows of the deleted game remain in %s", n, table)
		}
	}
}

// requireDeletionEntry requires the audit log to hold exactly one entry, of
// the admin's deletion of the game.
func requireDeletionEntry(t *testing.T, admin *gamer, id int64, name string, phase nommiev1.Phase, from, to time.Time) {
	t.Helper()
	entries := admin.adminAuditAll()
	if len(entries) != 1 {
		t.Fatalf("the audit log holds %d entries, want one: %v", len(entries), entries)
	}
	e := entries[0]
	if e.GetAction() != nommiev1.AuditAction_AUDIT_ACTION_DELETE_GAME {
		t.Errorf("the action is %v, want a game deleted", e.GetAction())
	}
	if e.GetActor().GetId() != admin.id || e.GetActor().GetDisplayName() != admin.name || !e.GetActor().GetAdmin() {
		t.Errorf("the actor is %v, want %s", e.GetActor(), admin.name)
	}
	if e.GetTarget() != nil {
		t.Errorf("a deletion has the target %v, want none", e.GetTarget())
	}
	if e.GetGameId() != id || e.GetGameName() != name || e.GetGamePhase() != phase {
		t.Errorf("the entry names game %d %q in phase %v, want %d %q in %v",
			e.GetGameId(), e.GetGameName(), e.GetGamePhase(), id, name, phase)
	}
	if at := e.GetAt().AsTime(); e.GetAt() == nil || at.Before(from) || at.After(to) {
		t.Errorf("the entry is at %v, want between %v and %v", e.GetAt(), from, to)
	}
}

// An admin who is not the host deletes a game not yet started and a game in
// progress: the game is gone, its streams are told, and one entry is added.
func TestAnAdminDeletesAnUnstartedGameAndAGameInProgress(t *testing.T) {
	t.Parallel()
	for _, started := range []bool{false, true} {
		name := "an unstarted game"
		if started {
			name = "a game in progress"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newStreamEnv(t)
			root := e.newAdmin("Root")
			var id int64
			var players []*gamer
			if started {
				tb := e.startedTable("Ann", "Ben", "Cat", "Don")
				id, players = tb.id, tb.seats[:]
			} else {
				id, players = e.fullPregame("Ann", "Ben")
			}
			phase := phaseOf(players[0].game(id))
			watching := []*watcher{}
			for _, p := range append([]*gamer{root}, players...) {
				w := e.watch(p, id, 0)
				w.nextSnapshot()
				watching = append(watching, w)
			}

			from := time.Now().Add(-time.Minute)
			gok(root, e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: players[0].current(id)})
			to := time.Now().Add(time.Minute)

			for _, w := range watching {
				w.expectDeleted()
			}
			requireGone(t, e.gameEnv, id, append([]*gamer{root}, players...)...)
			requireDeletionEntry(t, root, id, "table", phase, from, to)
		})
	}
}

// An admin deletes a finished game and an abandoned one, whether or not they
// played in it; it leaves each player's finished games.
func TestAnAdminDeletesAFinishedOrAbandonedGame(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		finished bool
		// admin is the index in the table's seats of the admin who deletes it,
		// or -1 for one who did not play.
		admin int
	}{
		{"finished, by one who did not play", true, -1},
		{"finished, by its host", true, 0},
		{"finished, by another player", true, 2},
		{"abandoned, by one who did not play", false, -1},
		{"abandoned, by a player", false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newGameEnv(t)
			var tb *gameTable
			var phase nommiev1.Phase
			if tc.finished {
				people := [4]*gamer{g.person("Ann"), g.person("Ben"), g.person("Cat"), g.person("Don")}
				tb = g.finishedAt(time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC), people)
				phase = nommiev1.Phase_PHASE_FINISHED
				for _, p := range tb.seats {
					list, err := p.listFinished(50, "")
					if err != nil || len(list.GetGames()) != 1 || list.GetGames()[0].GetGameId() != tb.id {
						t.Fatalf("%s: the finished games before the deletion are %v, err %v", p.name, list, err)
					}
				}
			} else {
				tb = g.abandonedTable("Ann", "Ben", "Cat", "Don")
				phase = nommiev1.Phase_PHASE_ABANDONED
			}
			admin := g.newAdmin("Root")
			if tc.admin >= 0 {
				admin = tb.seats[tc.admin]
				admin.makeAdmin()
			}
			if got := phaseOf(tb.seats[3].game(tb.id)); got != phase {
				t.Fatalf("the game is in phase %v, want %v", got, phase)
			}

			from := time.Now().Add(-time.Minute)
			gok(admin, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: tb.seats[3].current(tb.id)})
			to := time.Now().Add(time.Minute)

			requireGone(t, g, tb.id, append([]*gamer{admin}, tb.seats[:]...)...)
			requireDeletionEntry(t, admin, tb.id, "table", phase, from, to)
			if tc.finished {
				for _, p := range tb.seats {
					list, err := p.listFinished(50, "")
					if err != nil || len(list.GetGames()) != 0 {
						t.Errorf("%s: the finished games after the deletion are %v, err %v", p.name, list, err)
					}
				}
			}
		})
	}
}

// An admin who hosts a game that is not over deletes it as its host: no entry.
func TestAnAdminDeletesTheirOwnRunningGameAsItsHost(t *testing.T) {
	t.Parallel()
	for _, started := range []bool{false, true} {
		name := "an unstarted game"
		if started {
			name = "a game in progress"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGameEnv(t)
			var id int64
			var players []*gamer
			if started {
				tb := g.startedTable("Ann", "Ben", "Cat", "Don")
				id, players = tb.id, tb.seats[:]
			} else {
				id, players = g.fullPregame("Ann", "Ben")
			}
			host := players[0]
			host.makeAdmin()
			gok(host, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: host.current(id)})
			requireGone(t, g, id, players...)
			host.requireAuditCount(0)
		})
	}
}

// Someone who is not an admin is refused as before: NOT_HOST while the game is
// not over, GAME_OVER once it is finished or abandoned, the host included. A
// refusal changes nothing and adds no entry.
func TestARefusedDeleteChangesNothingAndAddsNoEntry(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	eve := g.person("Eve")

	pregame, pre := g.fullPregame("Pa", "Pb")
	running := g.startedTable("Ra", "Rb", "Rc", "Rd")
	finished := g.finishedAt(time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC),
		[4]*gamer{g.person("Fa"), g.person("Fb"), g.person("Fc"), g.person("Fd")})
	abandoned := g.abandonedTable("Aa", "Ab", "Ac", "Ad")

	del := func(p *gamer, id int64) error {
		_, err := gcall(p, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: p.current(id)})
		return err
	}
	for _, s := range []struct {
		name string
		id   int64
		// who may not delete it, and what refuses each.
		people []*gamer
	}{
		{"an unstarted game", pregame, []*gamer{pre[1], eve}},
		{"a game in progress", running.id, []*gamer{running.seats[1], running.seats[3], eve}},
	} {
		before := rowsOf(t, g, s.id)
		for _, p := range s.people {
			refused(t, del(p, s.id), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
		}
		if after := rowsOf(t, g, s.id); !maps.Equal(before, after) {
			t.Errorf("%s: rows were %v, now %v", s.name, before, after)
		}
	}
	for _, s := range []struct {
		name  string
		table *gameTable
	}{{"a finished game", finished}, {"an abandoned game", abandoned}} {
		before := rowsOf(t, g, s.table.id)
		for _, p := range s.table.seats {
			if code := refusedAny(t, del(p, s.table.id)); code != nommiev1.ErrorCode_ERROR_CODE_GAME_OVER {
				t.Errorf("%s: %s was refused with %v, want GAME_OVER", s.name, p.name, code)
			}
		}
		if after := rowsOf(t, g, s.table.id); !maps.Equal(before, after) {
			t.Errorf("%s: rows were %v, now %v", s.name, before, after)
		}
	}
	root.requireAuditCount(0)
}

func rowsOf(t *testing.T, g *gameEnv, id int64) map[string]int {
	t.Helper()
	return storedRows(t, g.acc.pool, id)
}

// An admin's delete still needs the game's current version.
func TestAnAdminsDeleteNeedsTheCurrentVersion(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	id, people := g.fullPregame("Ann", "Ben")
	current := people[0].current(id)
	if current < 2 {
		t.Fatalf("the game's version is %d, want a stale one to exist", current)
	}
	_, err := gcall(root, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: current - 1})
	refused(t, err, wantConflict(current-1, current))
	_, err = gcall(root, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id})
	refused(t, err, wantInvalid("version"))

	people[0].game(id)
	root.requireAuditCount(0)
	gok(root, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: current})
	root.requireAuditCount(1)
}
