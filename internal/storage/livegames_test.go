//go:build integration

package storage_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// startedWith returns a game in play between another host, the user and two AI
// players.
func startedWith(t tb, tx pgx.Tx, user engine.PlayerID) *table {
	h, host := newTable(t, tx, seedFrom(4))
	h.must(user, engine.Join{})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.AddAI{AI: cautious})
	h.must(host, engine.SetReady{Ready: true})
	h.must(user, engine.SetReady{Ready: true})
	h.must(host, startGame(h.g.State))
	return h
}

func TestLiveGamesOfAMissingUser(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	const missing engine.PlayerID = 1 << 50
	if _, err := storage.LiveGames(t.Context(), tx, missing); !errors.Is(err, storage.ErrNoUser) {
		t.Fatalf("got %v, want ErrNoUser", err)
	}
}

// A person is in a game not yet over in which a seat is theirs, one they left
// after its start included.
func TestLiveGamesCountsGamesNotOver(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	user := newUser(t, tx)
	count := func(what string, want int) {
		t.Helper()
		if got, err := storage.LiveGames(t.Context(), tx, user); err != nil || got != want {
			t.Errorf("after %s: LiveGames = %d, %v; want %d", what, got, err, want)
		}
	}

	newTable(t, tx, seedFrom(1))
	count("a game of someone else's", 0)
	h, _ := newTable(t, tx, seedFrom(2))
	h.must(user, engine.Join{})
	count("joining a game", 1)
	h.must(user, engine.Leave{})
	count("leaving it before its start", 0)

	startedWith(t, tx, user)
	count("the start of a game", 1)
	startedWith(t, tx, user).must(user, engine.Leave{StandIn: standIn})
	count("leaving a started game", 2)

	host := newUser(t, tx)
	left := standIn
	left.Original = engine.Human{Player: user, Joined: 2}
	for _, second := range []engine.Occupant{engine.Human{Player: user, Joined: 2}, left} {
		finishedCopy(t, tx, host, [engine.Seats]engine.Occupant{
			engine.Human{Player: host, Joined: 1}, second, cautious, cautious,
		}, day(2022, 1, 1))
	}
	count("finishing two games", 2)
}
