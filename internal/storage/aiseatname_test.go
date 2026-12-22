//go:build integration

package storage_test

import (
	"math/rand/v2"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

// seatNames returns the name of the AI in each seat of a game in any phase,
// and "" for a seat a human or nobody holds.
func seatNames(t tb, state engine.State) [engine.Seats]string {
	var seats [engine.Seats]engine.Occupant
	switch s := state.(type) {
	case engine.Pregame:
		seats = s.Seats
	case engine.Bidding:
		seats = s.Seats
	case engine.TrumpSelection:
		seats = s.Seats
	case engine.Playing:
		seats = s.Seats
	case engine.Finished:
		seats = s.Seats
	case engine.Abandoned:
		seats = s.Seats
	default:
		t.Fatalf("no seats in %T", state)
	}
	var names [engine.Seats]string
	for i, occupant := range seats {
		if a, ok := occupant.(engine.AI); ok {
			names[i] = a.Name
		}
	}
	return names
}

func loadNames(t tb, tx pgx.Tx, id storage.GameID) [engine.Seats]string {
	g, err := storage.Load(t.Context(), tx, id)
	if err != nil {
		t.Fatalf("loading game %d: %v", id, err)
	}
	return seatNames(t, g.State)
}

func requireNames(t *testing.T, when string, got, want [engine.Seats]string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: the AI seats are named %q, want %q", when, got, want)
	}
}

// Criterion 11: a seat's name survives a save and a load unchanged in every
// phase, through a change of personality and through a stand-in's taking the
// seat.
func TestAnAISeatsNameSurvivesSaveAndLoadInEveryPhase(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, host := newTable(t, tx, seedFrom(60))
	guest := newUser(t, tx)
	h.must(guest, engine.Join{})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.AddAI{AI: reckless})
	requireNames(t, "an unstarted game", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "", "HAL", "Ada"})

	h.must(host, engine.ChangeAI{Seat: 3, AI: cautious})
	requireNames(t, "after a change of personality", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "", "HAL", "Ada"})

	h.must(host, engine.SetReady{Ready: true})
	h.must(guest, engine.SetReady{Ready: true})
	h.must(host, startGame(h.g.State))
	requireNames(t, "a started game", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "", "HAL", "Ada"})

	h.playUntil(rand.New(rand.NewPCG(60, 1)), func(s engine.State) bool {
		_, playing := s.(engine.Playing)
		return playing
	})
	requireNames(t, "a game in play", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "", "HAL", "Ada"})

	h.must(guest, engine.Leave{StandIn: standIn})
	requireNames(t, "with a stand-in", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "Zen", "HAL", "Ada"})

	h.must(guest, engine.TakeSeatBack{})
	requireNames(t, "after the seat was taken back", loadNames(t, tx, h.g.ID), [engine.Seats]string{"", "", "HAL", "Ada"})

	finished, _ := copied(t, tx, 0, day(2022, 6, 1))
	requireNames(t, "a finished game", loadNames(t, tx, finished.ID), [engine.Seats]string{"", "", "HAL", "HAL"})
}

// Criterion 12.
func TestTheSchemaRefusesAnAISeatWithNoNameAndAHumanSeatWithOne(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// Seat 0 is the human's, seats 1 to 3 are AI players.
	h, _ := startedTable(t, tx, seedFrom(61), 1)
	id := int64(h.g.ID)

	requireRefused(t, tx, "an AI seat with no name", checkViolation, "",
		"UPDATE game_seats SET ai_name = NULL WHERE game_id = $1 AND seat = 1", id)
	requireRefused(t, tx, "an AI seat with an empty name", checkViolation, "",
		"UPDATE game_seats SET ai_name = '' WHERE game_id = $1 AND seat = 1", id)
	requireRefused(t, tx, "a human seat with a name", checkViolation, "",
		"UPDATE game_seats SET ai_name = 'Ada' WHERE game_id = $1 AND seat = 0", id)
	requireRefused(t, tx, "a human seat with an empty name", checkViolation, "",
		"UPDATE game_seats SET ai_name = '' WHERE game_id = $1 AND seat = 0", id)

	// Seat 1 of an unstarted game is free.
	free, _ := newTable(t, tx, seedFrom(64))
	const insert = `INSERT INTO game_seats (game_id, seat, kind, ai_personality, ai_difficulty, ai_version_major, ai_version_minor, ai_name)
		 VALUES ($1, 1, 'ai', 'p', 'd', 1, 0, $2)`
	requireRefused(t, tx, "an AI seat inserted with no name", checkViolation, "", insert, int64(free.g.ID), nil)
	requireRefused(t, tx, "an AI seat inserted with an empty name", checkViolation, "", insert, int64(free.g.ID), "")
	if err := refused(t, tx, insert, int64(free.g.ID), "Ada"); err != nil {
		t.Fatalf("an AI seat inserted with a name is refused: %v", err)
	}

	if err := refused(t, tx, "UPDATE game_seats SET ai_name = 'Orac' WHERE game_id = $1 AND seat = 1", id); err != nil {
		t.Fatalf("a new name for an AI seat is refused: %v", err)
	}
}

// Criterion 13, at the storage layer: the lobby's list carries each AI seat's
// name, for an AI the host added and for a stand-in.
func TestTheLobbyListCarriesAISeatNames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	unstarted, host := newTable(t, tx, seedFrom(62))
	unstarted.must(host, engine.AddAI{AI: cautious})
	unstarted.must(host, engine.AddAI{AI: reckless})

	started, users := startedTable(t, tx, seedFrom(63), 2)
	started.must(users[1], engine.Leave{StandIn: standIn})

	listed, err := storage.LobbyGames(t.Context(), tx)
	if err != nil {
		t.Fatalf("listing the lobby's games: %v", err)
	}
	want := map[storage.GameID][engine.Seats]string{
		unstarted.g.ID: {"", "HAL", "Ada", ""},
		started.g.ID:   {"", "Zen", "HAL", "HAL"},
	}
	found := 0
	for _, g := range listed {
		wantNames, ok := want[g.ID]
		if !ok {
			continue
		}
		found++
		var got [engine.Seats]string
		for i, occupant := range g.Seats {
			if a, ok := occupant.(engine.AI); ok {
				got[i] = a.Name
			}
		}
		requireNames(t, "the lobby's list", got, wantNames)
	}
	if found != len(want) {
		t.Errorf("%d of the %d games were listed", found, len(want))
	}
}

// Criterion 13, at the storage layer: a finished game's seats carry each AI's
// name, for an AI the host added and for a stand-in.
func TestTheFinishedListCarriesAISeatNames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u, other := newUser(t, tx), newUser(t, tx)
	playing := standIn
	playing.Original = engine.Human{Player: u, Joined: 1}
	at := day(2022, 3, 1)
	g := storagetest.CopyFinished(t, tx, storagetest.Copy{
		Name: "test game", Host: u,
		Seats:   [engine.Seats]engine.Occupant{playing, engine.Human{Player: other, Joined: 2}, cautious, reckless},
		Created: at, Started: at, Ended: at,
	})

	got := finishedGames(t, tx, u, nil, 10)
	if len(got) != 1 || got[0].ID != g.ID {
		t.Fatalf("the finished games are %v, want only game %d", finishedIDs(got), g.ID)
	}
	var names [engine.Seats]string
	for i, occupant := range got[0].Seats {
		if a, ok := occupant.(engine.AI); ok {
			names[i] = a.Name
		}
	}
	requireNames(t, "the finished list", names, [engine.Seats]string{"Zen", "", "HAL", "Ada"})
}
