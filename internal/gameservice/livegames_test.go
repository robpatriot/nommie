//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

const liveLimit = 20

// createGames creates n unstarted games hosted by user, and returns their ids.
func (e *env) createGames(user engine.PlayerID, n int) []storage.GameID {
	e.t.Helper()
	ids := make([]storage.GameID, n)
	for i := range ids {
		created, err := e.svc.CreateGame(e.t.Context(), user, "table", false)
		if err != nil {
			e.t.Fatalf("creating game %d of %d: %v", i+1, n, err)
		}
		ids[i] = created.ID
	}
	return ids
}

// userIn returns a new user who is in n live games.
func (e *env) userIn(n int) engine.PlayerID {
	e.t.Helper()
	user := e.user()
	e.createGames(user, n)
	return user
}

func (e *env) requireLive(user engine.PlayerID, want int) {
	e.t.Helper()
	var got int
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		var err error
		got, err = storage.LiveGames(e.t.Context(), tx, user)
		return err
	})
	if err != nil {
		e.t.Fatalf("counting live games: %v", err)
	}
	if got != want {
		e.t.Fatalf("user %d is in %d live games, want %d", user, got, want)
	}
}

// joinable returns an unstarted game of another host with a free seat.
func (e *env) joinable() storage.GameID {
	e.t.Helper()
	id, _ := e.pregame()
	return id
}

// onlyAIToTake returns an unstarted game of another host whose other seats all
// hold AI players.
func (e *env) onlyAIToTake() storage.GameID {
	e.t.Helper()
	id, host := e.pregame()
	for range engine.Seats - 1 {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	return id
}

// rows counts what is stored of games and their seats.
func (e *env) rows() (games, seats int) {
	e.t.Helper()
	err := e.pool.QueryRow(e.t.Context(),
		"SELECT (SELECT count(*) FROM games), (SELECT count(*) FROM game_seats)").Scan(&games, &seats)
	if err != nil {
		e.t.Fatalf("counting rows: %v", err)
	}
	return games, seats
}

func (e *env) requireCreateRefused(user engine.PlayerID) {
	e.t.Helper()
	games, seats := e.rows()
	created, err := e.svc.CreateGame(e.t.Context(), user, "one more", false)
	requireTooMany(e.t, err)
	if created != (gameservice.Created{}) {
		e.t.Fatalf("a refused create returned %+v", created)
	}
	if g, s := e.rows(); g != games || s != seats {
		e.t.Fatalf("a refused create left %d games and %d seats, want %d and %d", g, s, games, seats)
	}
}

// requireSeatRefused requires the action to be refused by the limit, leaving
// the game as it was.
func (e *env) requireSeatRefused(id storage.GameID, user engine.PlayerID, action engine.TableAction) {
	e.t.Helper()
	before := e.view(id, user)
	games, seats := e.rows()
	c, err := e.svc.ChangeTable(e.t.Context(), id, user, before.Version, action, time.Now())
	requireTooMany(e.t, err)
	if len(c.Events) != 0 || c.Lobby || len(c.Waited) != 0 {
		e.t.Fatalf("a refused %T returned %+v", action, c)
	}
	sameGame(e.t, e.view(id, user), before)
	if g, s := e.rows(); g != games || s != seats {
		e.t.Fatalf("a refused %T left %d games and %d seats, want %d and %d", action, g, s, games, seats)
	}
}

func requireTooMany(t *testing.T, err error) {
	t.Helper()
	var tooMany gameservice.TooManyGamesError
	if !errors.As(err, &tooMany) {
		t.Fatalf("got %v, want a TooManyGamesError", err)
	}
}

func TestCreateGameUpToTheLiveLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	user := e.userIn(liveLimit - 1)
	e.createGames(user, 1)
	e.requireLive(user, liveLimit)
	e.requireCreateRefused(user)
	e.requireCreateRefused(user)
	e.requireLive(user, liveLimit)
}

func TestTakingASeatUpToTheLiveLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	t.Run("join", func(t *testing.T) {
		e := &env{t: t, pool: e.pool, svc: e.svc}
		user := e.userIn(liveLimit - 1)
		first, second := e.joinable(), e.joinable()
		e.table(first, user, engine.Join{})
		e.requireLive(user, liveLimit)
		e.requireSeatRefused(second, user, engine.Join{})
		// A seat taken by joining counts for creating too.
		e.requireCreateRefused(user)
	})

	t.Run("AI seat before the start", func(t *testing.T) {
		e := &env{t: t, pool: e.pool, svc: e.svc}
		user := e.userIn(liveLimit - 1)
		first, second := e.onlyAIToTake(), e.onlyAIToTake()
		e.table(first, user, engine.TakeAISeat{})
		e.requireLive(user, liveLimit)
		e.requireSeatRefused(second, user, engine.TakeAISeat{})
	})
}

// Each case sends two requests at once from a person one game short of the
// limit, several times over, undoing the one that succeeded in between.
func TestTwoRequestsAtOnceCannotPassTheLiveLimit(t *testing.T) {
	t.Parallel()

	// A request is made ready by one goroutine, then sent by another. Its
	// undo gives up what it made if it succeeded.
	type request struct {
		send func() error
		undo func()
	}
	create := func(e *env, user engine.PlayerID) request {
		var created gameservice.Created
		return request{
			send: func() error {
				var err error
				created, err = e.svc.CreateGame(e.t.Context(), user, "at once", false)
				return err
			},
			undo: func() {
				if _, err := e.svc.Delete(e.t.Context(), created.ID, user, created.Version, time.Now()); err != nil {
					e.t.Fatalf("deleting game %d: %v", created.ID, err)
				}
			},
		}
	}
	seat := func(e *env, user engine.PlayerID, id storage.GameID, action engine.TableAction) request {
		version := e.view(id, user).Version
		return request{
			send: func() error {
				_, err := e.svc.ChangeTable(e.t.Context(), id, user, version, action, time.Now())
				return err
			},
			undo: func() {
				e.table(id, user, engine.Leave{})
				// Leaving frees the seat: give it back to an AI player.
				if _, ok := action.(engine.TakeAISeat); ok {
					host := e.view(id, user).View.(engine.PregameView).Host
					e.table(id, host, engine.AddAI{AI: ai.Default()})
				}
			},
		}
	}

	cases := []struct {
		name  string
		setUp func(e *env) func(user engine.PlayerID) [2]request
	}{
		{"both create", func(e *env) func(engine.PlayerID) [2]request {
			return func(user engine.PlayerID) [2]request {
				return [2]request{create(e, user), create(e, user)}
			}
		}},
		{"both join different games", func(e *env) func(engine.PlayerID) [2]request {
			a, b := e.joinable(), e.joinable()
			return func(user engine.PlayerID) [2]request {
				return [2]request{seat(e, user, a, engine.Join{}), seat(e, user, b, engine.Join{})}
			}
		}},
		{"one creates and one joins", func(e *env) func(engine.PlayerID) [2]request {
			a := e.joinable()
			return func(user engine.PlayerID) [2]request {
				return [2]request{create(e, user), seat(e, user, a, engine.Join{})}
			}
		}},
		{"one joins and one takes an AI seat", func(e *env) func(engine.PlayerID) [2]request {
			a, b := e.joinable(), e.onlyAIToTake()
			return func(user engine.PlayerID) [2]request {
				return [2]request{seat(e, user, a, engine.Join{}), seat(e, user, b, engine.TakeAISeat{})}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			requests := c.setUp(e)
			user := e.userIn(liveLimit - 1)
			for range 8 {
				pair := requests(user)
				errs := together(len(pair), func(i int) error { return pair[i].send() })
				won := 0
				if errs[0] != nil {
					won = 1
				}
				if errs[won] != nil {
					t.Fatalf("both were refused: %v and %v", errs[0], errs[1])
				}
				requireTooMany(t, errs[1-won])
				e.requireLive(user, liveLimit)
				pair[won].undo()
				e.requireLive(user, liveLimit-1)
			}
		})
	}
}
