//go:build integration

package storage_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
	"github.com/robpatriot/nommie/internal/testdb"
)

// sandbox is one generated case's transaction.
type sandbox struct {
	tx pgx.Tx
	// finished stores a finished game with the given occupant in its second
	// seat.
	finished func(second engine.Occupant)
}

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

// LiveGames counts the games not yet started or in progress in which a seat is
// the user's, whatever else they have been part of.
func TestLiveGamesCountsTheSeatsOfGamesNotOver(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)

	// Each makes one game that the user has had something to do with, and says
	// how much it adds to the count.
	games := map[string]func(rt *rapid.T, s sandbox, user engine.PlayerID) int{
		"unstarted, joined": func(rt *rapid.T, s sandbox, user engine.PlayerID) int {
			h, _ := newTable(rt, s.tx, seedFrom(1))
			h.must(user, engine.Join{})
			return 1
		},
		"unstarted, left": func(rt *rapid.T, s sandbox, user engine.PlayerID) int {
			h, _ := newTable(rt, s.tx, seedFrom(2))
			h.must(user, engine.Join{})
			h.must(user, engine.Leave{})
			return 0
		},
		"someone else's": func(rt *rapid.T, s sandbox, _ engine.PlayerID) int {
			newTable(rt, s.tx, seedFrom(3))
			return 0
		},
		"in play": func(rt *rapid.T, s sandbox, user engine.PlayerID) int {
			h := startedWith(rt, s.tx, user)
			h.play(rand.New(rand.NewPCG(5, 7)), rapid.IntRange(0, 8).Draw(rt, "moves"))
			return 1
		},
		"in play, left": func(rt *rapid.T, s sandbox, user engine.PlayerID) int {
			h := startedWith(rt, s.tx, user)
			h.must(user, engine.Leave{StandIn: standIn})
			return 1
		},
		"abandoned": func(rt *rapid.T, s sandbox, user engine.PlayerID) int {
			h := startedWith(rt, s.tx, user)
			host := hostOf(rt, h.g.State)
			h.must(user, engine.Leave{StandIn: standIn})
			h.must(host, engine.Leave{StandIn: standIn})
			if _, ok := h.g.State.(engine.Abandoned); !ok {
				rt.Fatalf("the game is %T, want abandoned", h.g.State)
			}
			return 0
		},
		"finished": func(_ *rapid.T, s sandbox, user engine.PlayerID) int {
			s.finished(engine.Human{Player: user, Joined: 1})
			return 0
		},
		"finished, left": func(_ *rapid.T, s sandbox, user engine.PlayerID) int {
			left := standIn
			left.Original = engine.Human{Player: user, Joined: 2}
			s.finished(left)
			return 0
		},
	}
	kinds := []string{
		"unstarted, joined", "unstarted, left", "someone else's", "in play",
		"in play, left", "abandoned", "finished", "finished, left",
	}

	rapid.Check(t, func(rt *rapid.T) {
		sp, err := tx.Begin(rt.Context())
		if err != nil {
			rt.Fatalf("beginning: %v", err)
		}
		defer func() { _ = sp.Rollback(context.Background()) }()
		in := sandbox{tx: sp}
		in.finished = func(second engine.Occupant) {
			now := time.Now()
			host := newUser(rt, sp)
			storagetest.CopyFinished(t, sp, storagetest.Copy{
				Name:    "done",
				Host:    host,
				Seats:   [engine.Seats]engine.Occupant{engine.Human{Player: host, Joined: 3}, second, cautious, cautious},
				Created: now,
				Started: now,
				Ended:   now,
			})
		}

		user := newUser(rt, sp)
		want := 0
		for _, kind := range rapid.SliceOfN(rapid.SampledFrom(kinds), 0, 6).Draw(rt, "games") {
			want += games[kind](rt, in, user)
		}
		got, err := storage.LiveGames(rt.Context(), sp, user)
		if err != nil {
			rt.Fatalf("counting: %v", err)
		}
		if got != want {
			rt.Fatalf("LiveGames = %d, want %d", got, want)
		}
	})
}

func TestLiveGamesOfAMissingUser(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	const missing engine.PlayerID = 1 << 50
	if _, err := storage.LiveGames(t.Context(), tx, missing); !errors.Is(err, storage.ErrNoUser) {
		t.Fatalf("got %v, want ErrNoUser", err)
	}
}
