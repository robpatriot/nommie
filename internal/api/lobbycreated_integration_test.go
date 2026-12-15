//go:build integration

package api_test

import (
	"testing"
	"time"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// Each entry of a lobby's lists carries the creation time stored on the
// game's row, in all three lists.
func TestEveryLobbyEntryCarriesItsGamesCreationTime(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	viewer := e.person("Vera")
	hostOfJoin := e.person("Hana")

	watchID := e.startedTable("Ann", "Ben", "Cat", "Don").id
	joinID, _ := hostOfJoin.create("open table")
	mineID, _ := viewer.create("my table")

	// Distinct, well-past instants with microsecond parts, so that an entry
	// given another game's time, or a time cut short, is told apart.
	set := map[int64]time.Time{
		watchID: time.Date(2021, 3, 4, 5, 6, 7, 123456000, time.UTC),
		joinID:  time.Date(2022, 4, 5, 6, 7, 8, 654321000, time.UTC),
		mineID:  time.Date(2023, 5, 6, 7, 8, 9, 111111000, time.UTC),
	}
	stored := map[int64]time.Time{}
	for id, at := range set {
		if _, err := e.acc.pool.Exec(t.Context(), "UPDATE games SET created_at = $1 WHERE id = $2", at, id); err != nil {
			t.Fatalf("setting the creation time of game %d: %v", id, err)
		}
		// The row is the reference, not what was written.
		var read time.Time
		if err := e.acc.pool.QueryRow(t.Context(), "SELECT created_at FROM games WHERE id = $1", id).Scan(&read); err != nil {
			t.Fatalf("reading the creation time of game %d: %v", id, err)
		}
		stored[id] = read
	}

	lists := e.watchLobby(viewer, "").requireLobby(games(mineID), games(joinID), games(watchID))
	check := func(list string, entry *nommiev1.LobbyGame) {
		t.Helper()
		if entry.GetCreatedAt() == nil {
			t.Errorf("the entry in %s for game %d has no created_at", list, entry.GetGameId())
			return
		}
		if got, want := entry.GetCreatedAt().AsTime(), stored[entry.GetGameId()]; !got.Equal(want) {
			t.Errorf("the entry in %s for game %d has created_at %v, want the row's %v", list, entry.GetGameId(), got, want)
		}
	}
	check("my games", lists.GetMyGames()[0])
	check("games to join", lists.GetGamesToJoin()[0])
	check("games to watch", lists.GetGamesToWatch()[0])
}

// A move in a game changes no lobby token: a stream opened after the moves
// with the token held before them is answered with a heartbeat carrying it,
// for a person at the table and for one watching.
func TestAMoveChangesNoLobbyToken(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	watcher := e.person("Wes")

	seated := e.watchLobby(tb.seats[0], "").requireLobby(games(tb.id), nil, nil).GetToken()
	watching := e.watchLobby(watcher, "").requireLobby(nil, nil, games(tb.id)).GetToken()

	snap := tb.seats[0].game(tb.id)
	for range 3 {
		actor, view := tb.toAct(snap)
		tb.move(actor, view, 0)
		snap = tb.seats[0].game(tb.id)
	}

	for name, held := range map[string]struct {
		who   *gamer
		token string
	}{"a person at the table": {tb.seats[0], seated}, "a person watching": {watcher, watching}} {
		m := e.watchLobby(held.who, held.token).next()
		if m.GetHeartbeat().GetToken() != held.token {
			t.Errorf("for %s, a stream opened with the token held before the moves began with %v, want a heartbeat with it", name, m)
		}
	}
}
