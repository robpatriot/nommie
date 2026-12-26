//go:build integration

package api_test

import (
	"maps"
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// The host deletes an unstarted game: everything stored for it goes, every
// later call answers GAME_NOT_FOUND, and another game is left as it was.
func TestTheHostDeletesAPregame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, bo := g.person("Hana"), g.person("Bo")
	id, _ := hana.create("doomed")
	gok(bo, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 1})
	otherID, _ := bo.create("kept")
	other := bo.game(otherID)

	rows := storedRows(t, g.acc.pool, id)
	if rows["games"] != 1 || rows["game_seats"] != 2 {
		t.Fatalf("an unstarted game of two stores %v", rows)
	}
	users := countUsers(t, g.acc.pool)
	gok(hana, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: hana.current(id)})

	for table, n := range storedRows(t, g.acc.pool, id) {
		if n != 0 {
			t.Errorf("%d rows of the deleted game remain in %s", n, table)
		}
	}
	if got := countUsers(t, g.acc.pool); got != users {
		t.Errorf("%d users remain, want %d", got, users)
	}
	for _, p := range []*gamer{hana, bo} {
		_, err := p.get(id)
		refused(t, err, wantNotFound)
		for _, a := range g.gameActions(bo.id) {
			refused(t, a.call(p, id, 1), wantNotFound)
		}
	}
	bo.unchanged(otherID, other)
	if rows := storedRows(t, g.acc.pool, otherID); rows["games"] != 1 || rows["game_seats"] != 1 {
		t.Errorf("the other game stores %v, want its game and its one seat", rows)
	}
}

// Anyone but the host is refused, in the pregame and in a game in progress, and
// nothing is removed.
func TestOnlyTheHostMayDelete(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	eve := g.person("Eve")

	pregame, people := g.fullPregame("Ann", "Ben")
	tb := g.startedTable("Cal", "Dot", "Eli", "Fay")
	for _, s := range []struct {
		name  string
		id    int64
		host  *gamer
		other []*gamer
	}{
		{"an unstarted game", pregame, people[0], []*gamer{people[1], eve}},
		{"a game in progress", tb.id, tb.seats[0], []*gamer{tb.seats[1], tb.seats[3], eve}},
	} {
		before := s.host.game(s.id)
		rows := storedRows(t, g.acc.pool, s.id)
		for _, p := range s.other {
			_, err := gcall(p, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: s.id, Version: before.GetVersion()})
			if err == nil {
				t.Fatalf("%s: %s deleted a game that is not theirs", s.name, p.name)
			}
			refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
		}
		s.host.unchanged(s.id, before)
		if got := storedRows(t, g.acc.pool, s.id); !maps.Equal(got, rows) {
			t.Errorf("%s: rows were %v, now %v", s.name, rows, got)
		}
	}
}

// A game in progress is deleted with its rounds, bids, tricks and plays.
func TestTheHostDeletesAGameInProgress(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	// Four bids, a trump and three cards.
	for range 8 {
		actor, own := tb.toAct(tb.seats[0].game(tb.id))
		tb.move(actor, own, 0)
	}
	other := g.startedTable("Eli", "Fay", "Gus", "Ida")
	otherSnap := other.seats[0].game(other.id)

	rows := storedRows(t, g.acc.pool, tb.id)
	for _, table := range []string{"games", "game_seats", "rounds", "bids", "tricks", "plays"} {
		if rows[table] == 0 {
			t.Fatalf("a game in progress has no rows in %s: %v", table, rows)
		}
	}
	otherRows := storedRows(t, g.acc.pool, other.id)
	gok(tb.seats[0], c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: tb.seats[0].current(tb.id)})
	for table, n := range storedRows(t, g.acc.pool, tb.id) {
		if n != 0 {
			t.Errorf("%d rows remain in %s", n, table)
		}
	}
	for _, p := range tb.seats {
		_, err := p.get(tb.id)
		refused(t, err, wantNotFound)
	}
	other.seats[0].unchanged(other.id, otherSnap)
	if got := storedRows(t, g.acc.pool, other.id); !maps.Equal(got, otherRows) {
		t.Errorf("the other game stored %v, now %v", otherRows, got)
	}
}

// When the host leaves, the host's powers pass to the human seated longest
// among those still playing; a former host who takes their seat back does not
// get them back at once.
func TestTheHostRolePassesOnLeaving(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client

	// In an unstarted game.
	id, people := g.fullPregame("Ann", "Ben", "Cat")
	ann, ben, cat := people[0], people[1], people[2]
	gok(ann, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: ann.current(id)})
	pregame := pregameOf(t, ben.game(id))
	if pregame.GetHostUserId() != ben.id || !pregame.GetViewerIsHost() {
		t.Errorf("after the host left the unstarted game, the host is %d (viewer is host: %v), want Ben, %d", pregame.GetHostUserId(), pregame.GetViewerIsHost(), ben.id)
	}
	if pregameOf(t, cat.game(id)).GetViewerIsHost() || pregameOf(t, ann.game(id)).GetViewerIsHost() {
		t.Error("someone other than the new host is shown host controls")
	}
	_, err := gcall(ann, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: ben.current(id)})
	refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
	gok(ben, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: ben.current(id)})

	// In a game in progress.
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	ann, ben, cat, don := tb.seats[0], tb.seats[1], tb.seats[2], tb.seats[3]
	hostOf := func() int64 { return progressOf(don.game(tb.id)).GetHostUserId() }
	leave := func(p *gamer) {
		gok(p, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: p.current(tb.id)})
	}
	back := func(p *gamer) {
		gok(p, c.TakeSeatBack, &nommiev1.TakeSeatBackRequest{GameId: tb.id, Version: p.current(tb.id)})
	}
	if hostOf() != ann.id {
		t.Fatalf("the host is %d, want Ann", hostOf())
	}
	leave(ann)
	if hostOf() != ben.id {
		t.Errorf("after Ann left, the host is %d, want Ben (%d), seated longest of those playing", hostOf(), ben.id)
	}
	back(ann)
	if hostOf() != ben.id {
		t.Errorf("after Ann took her seat back, the host is %d, want Ben still", hostOf())
	}
	_, err = gcall(ann, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: ann.current(tb.id)})
	refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
	// Ann kept her place in the order of who has been seated longest.
	leave(ben)
	if hostOf() != ann.id {
		t.Errorf("after Ben left, the host is %d, want Ann (%d), who sat down first", hostOf(), ann.id)
	}
	leave(ann)
	leave(cat)
	if hostOf() != don.id {
		t.Errorf("with only Don playing the host is %d, want Don (%d)", hostOf(), don.id)
	}
	if !progressOf(don.game(tb.id)).GetLeaveDeletesGame() {
		t.Error("the last human playing is not told that leaving deletes the game")
	}
	gok(don, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: don.current(tb.id)})
}
