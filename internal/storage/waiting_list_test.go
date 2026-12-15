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
	"github.com/robpatriot/nommie/internal/storage/storagetest"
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

func TestWaitingGamesOrder(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	seed := 400

	next := func() engine.Seed { seed++; return seedFrom(seed) }
	var withOthers, alone []storage.GameID
	// started makes a started game in which the user comes to be waited on
	// since the instant, and records it in the list.
	started := func(into *[]storage.GameID, humans int, since time.Time, leaver bool) *table {
		if leaver {
			// The other human leaves as soon as the game starts, then play goes on.
			h, users := startedHostedBy(t, tx, next(), u, humans, since)
			h.mustAt(since, users[1], engine.Leave{StandIn: standIn})
			playUntilDue(t, h, u, rand.New(rand.NewPCG(2, 3)), since)
			requireWaitSince(t, tx, h.g.ID, u, since)
			*into = append(*into, h.g.ID)
			return h
		}
		h, _ := dueGame(t, tx, next(), u, humans, since)
		*into = append(*into, h.g.ID)
		return h
	}

	// Games with another human playing. B and E have waited equally long.
	b := started(&withOthers, 2, day(2020, 2, 1), false)
	e := started(&withOthers, 2, day(2020, 2, 1), false)
	started(&withOthers, 2, day(2020, 3, 1), false)

	// Games in which the user is the only human playing, though they have
	// waited longer. The first is a game in which the other human left and an
	// AI plays their seat.
	started(&alone, 2, day(2005, 1, 1), true)
	started(&alone, 1, day(2010, 1, 1), false)
	for _, since := range []time.Time{day(2012, 1, 1), day(2013, 1, 1), day(2014, 1, 1), day(2015, 1, 1), day(2016, 1, 1)} {
		started(&alone, 1, since, false)
	}

	want := append(slices.Clone(withOthers), alone...)
	if len(want) <= 5 {
		t.Fatalf("the test lists %d games, it must be more than five", len(want))
	}
	// B was created before E, so it has the lower id.
	if b.g.ID >= e.g.ID {
		t.Fatalf("ids %d and %d are not in creation order", b.g.ID, e.g.ID)
	}

	if got := waitingGames(t, tx, u); !slices.Equal(got, want) {
		t.Fatalf("the list is %v, want %v", got, want)
	}
}

func TestWaitingGamesOrderIgnoresCreationOrderAndIdForUnequalTimes(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	first, _ := dueGame(t, tx, seedFrom(500), u, 1, day(2020, 1, 3))
	second, _ := dueGame(t, tx, seedFrom(501), u, 1, day(2020, 1, 1))
	third, _ := dueGame(t, tx, seedFrom(502), u, 1, day(2020, 1, 2))
	want := []storage.GameID{second.g.ID, third.g.ID, first.g.ID}
	if got := waitingGames(t, tx, u); !slices.Equal(got, want) {
		t.Fatalf("the list is %v, want %v", got, want)
	}
}

func TestWaitingGamesEqualTimesGoByAscendingID(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	var ids []storage.GameID
	for i := range 4 {
		h, _ := dueGame(t, tx, seedFrom(510+i), u, 1, day(2020, 5, 5))
		ids = append(ids, h.g.ID)
	}
	if got := waitingGames(t, tx, u); !slices.Equal(got, ids) {
		t.Fatalf("the list is %v, want %v", got, ids)
	}
}

func TestWaitingGamesFollowsWhenTheWaitBeganNotTheLatestChange(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	older, users := dueGame(t, tx, seedFrom(515), u, 2, day(2020, 1, 1))
	newer, _ := dueGame(t, tx, seedFrom(516), u, 1, day(2020, 1, 2))
	// A later change to the older game, while the user is still due: the other
	// human leaves, which rewrites the seats.
	older.mustAt(day(2020, 1, 3), users[1], engine.Leave{StandIn: standIn})
	requireWaitSince(t, tx, older.g.ID, u, day(2020, 1, 1))
	requireWaitSince(t, tx, newer.g.ID, u, day(2020, 1, 2))
	want := []storage.GameID{older.g.ID, newer.g.ID}
	if got := waitingGames(t, tx, u); !slices.Equal(got, want) {
		t.Fatalf("the list is %v, want %v", got, want)
	}
}

func TestWaitingGamesOfAUserWithNoSeats(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	stranger := newUser(t, tx)
	host := newUser(t, tx)
	dueGame(t, tx, seedFrom(520), host, 1, day(2020, 1, 1))
	if got := waitingGames(t, tx, stranger); len(got) != 0 {
		t.Fatalf("a user with no seats is waited on in %v", got)
	}
}

func TestWaitingGamesOnlyListsTheUsersOwnWaits(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	host := newUser(t, tx)
	h, users := dueGame(t, tx, seedFrom(530), host, 2, day(2020, 1, 1))
	guest := users[1]
	// Only one human is due at a time, and it is the host.
	if got := waitingGames(t, tx, guest); len(got) != 0 {
		t.Fatalf("a human who is not due is waited on in %v", got)
	}
	if got := waitingGames(t, tx, host); !slices.Equal(got, []storage.GameID{h.g.ID}) {
		t.Fatalf("the human who is due is waited on in %v, want just game %d", got, h.g.ID)
	}
}

func TestWaitingGamesDoesNotListAStartedGameWhileAnAIPlayerActs(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	at := day(2020, 1, 1)
	u := newUser(t, tx)
	h, _ := startedHostedBy(t, tx, seedFrom(535), u, 1, at)
	rng := rand.New(rand.NewPCG(9, 9))
	for slices.Contains(engine.WaitingOn(h.g.State), u) {
		h.playAt(at, rng, 1)
	}
	if _, ok := engine.ToAct(h.g.State); !ok {
		t.Fatal("the game ended before an AI player was to act")
	}
	if got := waitingGames(t, tx, u); len(got) != 0 {
		t.Fatalf("a game in which an AI player is to act is listed: %v", got)
	}
}

func TestWaitingGamesNeverListsAPregame(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	at := day(2020, 1, 1)
	host, guest := newUser(t, tx), newUser(t, tx)
	h := newPregameHostedBy(t, tx, seedFrom(550), host)
	none := func(step string) {
		t.Helper()
		for _, u := range []engine.PlayerID{host, guest} {
			if got := waitingGames(t, tx, u); len(got) != 0 {
				t.Fatalf("after %s user %d is waited on in %v", step, u, got)
			}
		}
	}
	none("creation, with the host unready")
	h.mustAt(at, guest, engine.Join{})
	none("a join, with both unready")
	h.mustAt(at, host, engine.AddAI{AI: cautious})
	h.mustAt(at, host, engine.AddAI{AI: reckless})
	none("a full table with nobody ready")
	h.mustAt(at, guest, engine.SetReady{Ready: true})
	none("the guest ready and the host not")
	h.mustAt(at, host, engine.SetReady{Ready: true})
	none("a full table, every human ready, the host to start it")
}

func TestWaitingGamesNeverListsFinishedOrAbandonedGames(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	u := newUser(t, tx)
	at := day(2021, 1, 1)

	guest := newUser(t, tx)
	users := []engine.PlayerID{u, guest}
	storagetest.CopyFinished(t, tx, storagetest.Copy{
		Name: "test game",
		Host: u,
		Seats: [engine.Seats]engine.Occupant{
			engine.Human{Player: u, Joined: 1}, engine.Human{Player: guest, Joined: 2}, cautious, cautious,
		},
		Created: at, Started: at, Ended: at,
	})

	abandoned, users2 := startedHostedBy(t, tx, seedFrom(541), u, 2, at)
	abandoned.playAt(at, rand.New(rand.NewPCG(3, 4)), 7)
	for _, p := range users2 {
		abandoned.mustAt(at, p, engine.Leave{StandIn: standIn})
	}
	if abandoned.g.State.Phase() != engine.PhaseAbandoned {
		t.Fatalf("phase %d, want abandoned", abandoned.g.State.Phase())
	}

	for _, p := range append(users, users2...) {
		if got := waitingGames(t, tx, p); len(got) != 0 {
			t.Fatalf("user %d is waited on in %v after both games ended", p, got)
		}
	}
}
