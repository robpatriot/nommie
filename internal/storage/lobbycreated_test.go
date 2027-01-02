//go:build integration

package storage_test

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// LobbyGames returns each game's creation time, as stored on its row, and the
// names of its AI players, for a game not yet started and for one in progress
// with a stand-in.
func TestLobbyGamesReturnsCreationTimesAndAINames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	pregame, host := newTable(t, tx, seedFrom(40))
	pregame.must(host, engine.AddAI{AI: cautious})
	pregame.must(host, engine.AddAI{AI: reckless})
	started, users := startedTable(t, tx, seedFrom(41), 2)
	started.must(users[1], engine.Leave{StandIn: standIn})

	type listing struct {
		created time.Time
		names   [engine.Seats]string
	}
	// Distinct instants with microsecond parts, which the column keeps.
	want := map[storage.GameID]listing{
		pregame.g.ID: {time.Date(2021, 3, 4, 5, 6, 7, 123456000, time.UTC), [engine.Seats]string{"", "HAL", "Ada", ""}},
		started.g.ID: {time.Date(2022, 4, 5, 6, 7, 8, 654321000, time.UTC), [engine.Seats]string{"", "Zen", "HAL", "HAL"}},
	}
	for id, w := range want {
		exec(t, tx, "UPDATE games SET created_at = $1 WHERE id = $2", w.created, id)
	}

	listed, err := storage.LobbyGames(t.Context(), tx)
	if err != nil {
		t.Fatalf("listing the lobby's games: %v", err)
	}
	if len(listed) != len(want) {
		t.Fatalf("%d games listed, want %d", len(listed), len(want))
	}
	for _, g := range listed {
		var names [engine.Seats]string
		for seat, occupant := range g.Seats {
			if ai, ok := occupant.(engine.AI); ok {
				names[seat] = ai.Name
			}
		}
		if w := want[g.ID]; !g.Created.Equal(w.created) || names != w.names {
			t.Errorf("game %d is listed as created at %v with the AI names %q, want %v and %q",
				g.ID, g.Created, names, w.created, w.names)
		}
	}
}
