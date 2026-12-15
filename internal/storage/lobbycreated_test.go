//go:build integration

package storage_test

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// LobbyGames returns each game's creation time, as stored on its row, for a
// game not yet started and for one in progress.
func TestLobbyGamesReturnsEachGamesCreationTime(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	pregame, _ := newTable(t, tx, seedFrom(40))
	started, _ := startedTable(t, tx, seedFrom(41), 2)

	// Distinct instants with microsecond parts, which the column keeps.
	set := map[storage.GameID]time.Time{
		pregame.g.ID: time.Date(2021, 3, 4, 5, 6, 7, 123456000, time.UTC),
		started.g.ID: time.Date(2022, 4, 5, 6, 7, 8, 654321000, time.UTC),
	}
	stored := map[storage.GameID]time.Time{}
	for id, at := range set {
		if _, err := tx.Exec(t.Context(), "UPDATE games SET created_at = $1 WHERE id = $2", at, id); err != nil {
			t.Fatalf("setting the creation time: %v", err)
		}
		var read time.Time
		if err := tx.QueryRow(t.Context(), "SELECT created_at FROM games WHERE id = $1", id).Scan(&read); err != nil {
			t.Fatalf("reading the creation time: %v", err)
		}
		stored[id] = read
	}

	listed, err := storage.LobbyGames(t.Context(), tx)
	if err != nil {
		t.Fatalf("listing the lobby's games: %v", err)
	}
	found := 0
	for _, g := range listed {
		want, ok := stored[g.ID]
		if !ok {
			continue
		}
		found++
		if !g.Created.Equal(want) {
			t.Errorf("game %d is listed as created at %v, want the row's %v", g.ID, g.Created, want)
		}
	}
	if found != len(stored) {
		t.Errorf("%d of the %d games were listed", found, len(stored))
	}
}
