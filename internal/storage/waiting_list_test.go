//go:build integration

package storage_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// startedHostedBy returns a started game that the host hosts, with the given
// number of humans in all, the others being new users, and AI players in the
// other seats. Every change is made at the given instant, so a wait of the
// host that begins with any of them is dated at that instant.
func startedHostedBy(t tb, tx pgx.Tx, seed engine.Seed, host engine.PlayerID, humans int, at time.Time) (*table, []engine.PlayerID) {
	h := newPregameHostedBy(t, tx, seed, host)
	users := []engine.PlayerID{host}
	for len(users) < humans {
		u := newUser(t, tx)
		h.mustAt(at, u, engine.Join{})
		users = append(users, u)
	}
	for range engine.Seats - humans {
		h.mustAt(at, host, engine.AddAI{AI: cautious})
	}
	for _, u := range users {
		h.mustAt(at, u, engine.SetReady{Ready: true})
	}
	h.mustAt(at, host, startGame(h.g.State))
	return h, users
}

// playUntilDue makes random legal moves, each at the given instant, until the
// game waits on the user.
func playUntilDue(t tb, h *table, user engine.PlayerID, rng *rand.Rand, at time.Time) {
	for range 100 {
		if slices.Contains(engine.WaitingOn(h.g.State), user) {
			return
		}
		h.playAt(at, rng, 1)
	}
	t.Fatalf("the game did not come to wait on user %d", user)
}

// requireWaitSince requires the user's wait in the game to have the instant.
func requireWaitSince(t tb, tx pgx.Tx, id storage.GameID, user engine.PlayerID, want time.Time) {
	got, ok := waitTimes(t, tx, id)[user]
	if !ok || !got.Equal(want) {
		t.Fatalf("user %d waits in game %d since %v (waiting: %t), want %v", user, id, got, ok, want)
	}
}

// dueGame returns a started game hosted by the user, with the given number of
// humans, in which the user is due and has been since the instant: every change
// is made at it.
func dueGame(t tb, tx pgx.Tx, seed engine.Seed, u engine.PlayerID, humans int, since time.Time) (*table, []engine.PlayerID) {
	h, users := startedHostedBy(t, tx, seed, u, humans, since)
	playUntilDue(t, h, u, rand.New(rand.NewPCG(uint64(since.Unix()), 1)), since)
	requireWaitSince(t, tx, h.g.ID, u, since)
	return h, users
}

func waitingGames(t tb, tx pgx.Tx, u engine.PlayerID) []storage.GameID {
	got, err := storage.WaitingGames(t.Context(), tx, u)
	if err != nil {
		t.Fatalf("listing the games waiting on %d: %v", u, err)
	}
	return got
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }

// The games with another human playing come first, then the longest waiting,
// then the lowest id. The games are made in none of those orders.
func TestWaitingGamesOrder(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	seed := 400
	due := func(humans int, since time.Time) storage.GameID {
		seed++
		h, _ := dueGame(t, tx, seedFrom(seed), u, humans, since)
		return h.g.ID
	}

	alone2016 := due(1, day(2016, 1, 1))
	others2022 := due(2, day(2022, 1, 1))
	others2020 := due(2, day(2020, 1, 1))
	alsoOthers2020 := due(2, day(2020, 1, 1))
	alone2010 := due(1, day(2010, 1, 1))
	// The other human has left, and an AI plays their seat.
	h, users := startedHostedBy(t, tx, seedFrom(400), u, 2, day(2012, 1, 1))
	h.mustAt(day(2012, 1, 1), users[1], engine.Leave{StandIn: standIn})
	playUntilDue(t, h, u, rand.New(rand.NewPCG(2, 3)), day(2012, 1, 1))
	requireWaitSince(t, tx, h.g.ID, u, day(2012, 1, 1))

	want := []storage.GameID{others2020, alsoOthers2020, others2022, alone2010, h.g.ID, alone2016}
	if got := waitingGames(t, tx, u); !slices.Equal(got, want) {
		t.Fatalf("the list is %v, want %v", got, want)
	}
}
