//go:build integration

package storage_test

import (
	"context"
	crand "crypto/rand"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// tb is what the helpers need of a *testing.T or a *rapid.T.
type tb interface {
	Fatalf(format string, args ...any)
	Context() context.Context
}

// The AI fixtures' labels are made up: storage does not consult the AI
// package. Each carries a version, as every AI the game service seats does.
var (
	cautious = engine.AI{Personality: "cautious", Difficulty: "strong", Version: engine.AIVersion{Major: 3, Minor: 12}, Name: "HAL"}
	reckless = engine.AI{Personality: "reckless", Difficulty: "weak", Version: engine.AIVersion{Major: 1, Minor: 4}, Name: "Ada"}
	standIn  = engine.AI{Personality: "standin", Difficulty: "medium", Version: engine.AIVersion{Major: 2, Minor: 5}, Name: "Zen"}
)

// startGame returns the start of the game in state that keeps each AI seat's
// own version, where the game service would stamp the current one.
func startGame(state engine.State) engine.StartGame {
	var start engine.StartGame
	if pregame, ok := state.(engine.Pregame); ok {
		for seat, occupant := range pregame.Seats {
			if a, ok := occupant.(engine.AI); ok {
				start.Versions[seat] = a.Version
			}
		}
	}
	return start
}

// seedFrom returns a distinct, fixed seed for each n.
func seedFrom(n int) engine.Seed {
	var s engine.Seed
	for i := range s {
		s[i] = byte(n*31 + i*7 + 1)
	}
	return s
}

func newUser(t tb, tx pgx.Tx) engine.PlayerID {
	name := crand.Text()
	user, err := storage.CreateUser(t.Context(), tx, storage.NewUser{
		Subject:     name,
		Email:       name + "@example.test",
		DisplayName: name[:12],
	})
	if err != nil {
		t.Fatalf("creating a user: %v", err)
	}
	return user.ID
}

// table is a stored game being changed one saved change at a time. Every
// change is saved and loaded back, and the loaded game must equal the saved
// one.
type table struct {
	t     tb
	tx    pgx.Tx
	g     storage.Game
	saves int64
}

// newTable creates a user and an unstarted game that the user hosts.
func newTable(t tb, tx pgx.Tx, seed engine.Seed) (*table, engine.PlayerID) {
	host := newUser(t, tx)
	pregame, err := engine.NewPregame(seed, host)
	if err != nil {
		t.Fatalf("new game: %v", err)
	}
	created, err := storage.CreateGame(t.Context(), tx, "test game", "", pregame)
	if err != nil {
		t.Fatalf("creating a game: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("a new game is at version %d, want 1", created.Version)
	}
	loaded, err := storage.Load(t.Context(), tx, created.ID)
	if err != nil {
		t.Fatalf("loading a new game: %v", err)
	}
	if !reflect.DeepEqual(loaded, created) {
		t.Fatalf("a new game loads as\n%+v\nwant\n%+v", loaded, created)
	}
	return &table{t: t, tx: tx, g: loaded}, host
}

// startedTable returns a game that has started, with the given number of
// humans (the first is the host) and AI players in the other seats.
func startedTable(t tb, tx pgx.Tx, seed engine.Seed, humans int) (*table, []engine.PlayerID) {
	h, host := newTable(t, tx, seed)
	users := []engine.PlayerID{host}
	for len(users) < humans {
		u := newUser(t, tx)
		h.must(u, engine.Join{})
		users = append(users, u)
	}
	for range engine.Seats - humans {
		h.must(host, engine.AddAI{AI: cautious})
	}
	for _, u := range users {
		h.must(u, engine.SetReady{Ready: true})
	}
	h.must(host, startGame(h.g.State))
	return h, users
}

// change applies a change to the table and saves it. A change the rules
// refuse is returned and nothing is saved.
func (h *table) change(player engine.PlayerID, action engine.TableAction) error {
	after, events, err := engine.ApplyTable(h.g.State, player, action)
	if err != nil {
		return err
	}
	h.save(after, events)
	return nil
}

func (h *table) must(player engine.PlayerID, action engine.TableAction) {
	if err := h.change(player, action); err != nil {
		h.t.Fatalf("player %d: %T refused: %v", player, action, err)
	}
}

func (h *table) move(seat engine.Seat, action engine.Action) {
	after, events, err := engine.Apply(h.g.State, seat, action)
	if err != nil {
		h.t.Fatalf("seat %d: %+v refused: %v", seat, action, err)
	}
	h.save(after, events)
}

// save stores a change, loads the game back and requires both to agree with
// the engine.
func (h *table) save(after engine.State, events []engine.Event) {
	ctx := h.t.Context()
	saved, err := storage.Save(ctx, h.tx, h.g, after, events, time.Now())
	if err != nil {
		h.t.Fatalf("saving %+v: %v", events, err)
	}
	if saved.Version != h.g.Version+1 {
		h.t.Fatalf("saving %+v moved version %d to %d", events, h.g.Version, saved.Version)
	}
	if saved.ID != h.g.ID || saved.Name != h.g.Name {
		h.t.Fatalf("saving %+v changed the game's identity: %+v", events, saved)
	}
	if !reflect.DeepEqual(saved.State, after) {
		h.t.Fatalf("Save returned state\n%+v\nwant the engine's\n%+v", saved.State, after)
	}
	loaded, err := storage.Load(ctx, h.tx, h.g.ID)
	if err != nil {
		h.t.Fatalf("loading after %+v: %v", events, err)
	}
	if !reflect.DeepEqual(loaded, saved) {
		h.t.Fatalf("after %+v the game loads as\n%+v\nwant\n%+v", events, loaded, saved)
	}
	h.g = loaded
	h.saves++
}

// play makes up to n card-game moves, each chosen at random from the legal
// ones. A negative n plays to the end. It returns at once when no move is due.
func (h *table) play(rng *rand.Rand, n int) {
	for ; n != 0; n-- {
		seat, ok := engine.ToAct(h.g.State)
		if !ok {
			return
		}
		legal := engine.LegalActions(h.g.State)
		if len(legal) == 0 {
			h.t.Fatalf("seat %d is to act and has no legal action in %+v", seat, h.g.State)
		}
		h.move(seat, legal[rng.IntN(len(legal))])
	}
}

// playUntil makes card-game moves, each chosen at random from the legal ones,
// until done holds of the state. It fails if no move is due before then.
func (h *table) playUntil(rng *rand.Rand, done func(engine.State) bool) {
	for !done(h.g.State) {
		if _, ok := engine.ToAct(h.g.State); !ok {
			h.t.Fatalf("no move is due in a %T, and the stop does not hold", h.g.State)
		}
		h.play(rng, 1)
	}
}

// tableFrom returns a table that goes on from a stored game, such as a copy
// of the fixture game. Its count of saves starts at zero.
func tableFrom(t tb, tx pgx.Tx, g storage.Game) *table {
	return &table{t: t, tx: tx, g: g}
}

// copied stores a copy of the fixture game in the test's transaction: the
// finished game for round zero, else the start of that round's bidding. The
// seats are those of startedTable: two new users, the first hosting, and two
// AI players. It returns the copy and the users.
func copied(t *testing.T, tx pgx.Tx, round int, at time.Time) (storage.Game, []engine.PlayerID) {
	users := []engine.PlayerID{newUser(t, tx), newUser(t, tx)}
	c := storagetest.Copy{
		Name:    "test game",
		Host:    users[0],
		Seats:   [engine.Seats]engine.Occupant{engine.Human{Player: users[0], Joined: 1}, engine.Human{Player: users[1], Joined: 2}, cautious, cautious},
		Created: at,
		Started: at,
		Ended:   at,
		Round:   round,
	}
	return storagetest.CopyFinished(t, tx, c), users
}

// startedGameAfter returns a started game of two humans and two AI players,
// played for the given number of moves.
func startedGameAfter(t tb, tx pgx.Tx, n int, moves int) (*table, []engine.PlayerID) {
	h, users := startedTable(t, tx, seedFrom(n), 2)
	h.play(rand.New(rand.NewPCG(uint64(n), 7)), moves)
	return h, users
}

func hostOf(t tb, state engine.State) engine.PlayerID {
	switch s := state.(type) {
	case engine.Pregame:
		return s.Host
	case engine.Bidding:
		return s.Host
	case engine.TrumpSelection:
		return s.Host
	case engine.Playing:
		return s.Host
	case engine.Finished:
		return s.Host
	}
	t.Fatalf("no host in %+v", state)
	return 0
}

func queryInt(t tb, tx pgx.Tx, sql string, args ...any) int {
	var n int
	if err := tx.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// checkTimes requires started_at and ended_at to be set exactly when wanted,
// and in order.
func checkTimes(t tb, tx pgx.Tx, id storage.GameID, started, ended bool) {
	var created time.Time
	var startedAt, endedAt *time.Time
	err := tx.QueryRow(t.Context(), "SELECT created_at, started_at, ended_at FROM games WHERE id = $1", id).
		Scan(&created, &startedAt, &endedAt)
	if err != nil {
		t.Fatalf("reading the times: %v", err)
	}
	if (startedAt != nil) != started {
		t.Fatalf("started_at set: %t, want %t", startedAt != nil, started)
	}
	if (endedAt != nil) != ended {
		t.Fatalf("ended_at set: %t, want %t", endedAt != nil, ended)
	}
	if startedAt != nil && startedAt.Before(created) {
		t.Fatalf("started_at %v is before created_at %v", startedAt, created)
	}
	if endedAt != nil && startedAt != nil && endedAt.Before(*startedAt) {
		t.Fatalf("ended_at %v is before started_at %v", endedAt, startedAt)
	}
}
