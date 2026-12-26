//go:build integration

package gameservice_test

import (
	"context"
	"errors"
	"log/slog"
	mathrand "math/rand/v2"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// holdingPlayer plays as firstAllowed, and while hold is set stays in its
// choice until released.
type holdingPlayer struct {
	hold    atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (p *holdingPlayer) wait() {
	if p.hold.Load() {
		p.entered <- struct{}{}
		<-p.release
	}
}

func (p *holdingPlayer) Bid(v engine.BiddingView, rng *mathrand.Rand) int {
	p.wait()
	return firstAllowed{}.Bid(v, rng)
}

func (p *holdingPlayer) ChooseTrump(v engine.TrumpSelectionView, rng *mathrand.Rand) engine.Trump {
	p.wait()
	return firstAllowed{}.ChooseTrump(v, rng)
}

func (p *holdingPlayer) PlayCard(v engine.PlayingView, rng *mathrand.Rand) engine.Card {
	p.wait()
	return firstAllowed{}.PlayCard(v, rng)
}

// advanceToAI makes moves until an AI is to act.
func (e *env) advanceToAI(id storage.GameID, viewer engine.PlayerID) gameservice.Viewed {
	e.t.Helper()
	v := e.view(id, viewer)
	for range 100 {
		if aiDueIn(e.t, v.View) {
			return v
		}
		_, v = e.step(id, viewer, v)
	}
	e.t.Fatal("no AI was to act in 100 moves")
	return gameservice.Viewed{}
}

func requireConflict(t *testing.T, err error) {
	t.Helper()
	var conflict gameservice.VersionConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("got %v, want a VersionConflictError", err)
	}
}

// Criteria 1 and 2: while an AI chooses, no connection is held and a person's
// change succeeds; the choice is then stale and stores nothing.
func TestAPersonsChangeDuringAChoiceSucceedsAndTheChoiceStoresNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before []engine.TableAction // the guest's, before the AI reads
		during engine.TableAction   // the guest's, while the AI chooses
	}{
		"one of several people leaves": {nil, engine.Leave{}},
		"one who left takes their seat back": {
			[]engine.TableAction{engine.Leave{}}, engine.TakeSeatBack{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			player := &holdingPlayer{entered: make(chan struct{}, 1), release: make(chan struct{})}
			e := newEnvWith(t, player)
			release := sync.OnceFunc(func() { close(player.release) })
			id, users := e.started(2)
			host, guest := users[0], users[1]
			for _, action := range c.before {
				e.table(id, guest, action)
			}
			e.advanceToAI(id, host)

			turn, err := e.svc.ReadAITurn(t.Context(), id)
			if err != nil || !turn.Due {
				t.Fatalf("ReadAITurn: Due %v, %v", turn.Due, err)
			}
			player.hold.Store(true)
			type choice struct {
				move gameservice.AIMove
				err  error
			}
			chosen := make(chan choice, 1)
			var choosing sync.WaitGroup
			choosing.Go(func() {
				move, err := e.svc.ChooseAIMove(turn)
				chosen <- choice{move, err}
			})
			// Registered last, so run before the pool closes.
			t.Cleanup(func() {
				release()
				choosing.Wait()
			})
			select {
			case <-player.entered:
			case got := <-chosen:
				t.Fatalf("the choice ended without the player: %v", got.err)
			}

			if n := e.pool.Stat().AcquiredConns(); n != 0 {
				t.Errorf("%d connections are held while the player chooses, want none", n)
			}
			before := e.view(id, host).Version
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			changed, err := e.svc.ChangeTable(ctx, id, guest, before, c.during, time.Now())
			if err != nil {
				t.Fatalf("the change during the choice: %v", err)
			}
			if changed.Version != before+1 {
				t.Fatalf("the change gave version %d, want %d", changed.Version, before+1)
			}
			player.hold.Store(false)
			release()
			got := <-chosen
			if got.err != nil {
				t.Fatalf("ChooseAIMove: %v", got.err)
			}

			game, rows := e.view(id, host), e.storedRows(id)
			_, err = e.svc.StoreAIMove(t.Context(), got.move, time.Now())
			requireConflict(t, err)
			sameGame(t, e.view(id, host), game)
			if after := e.storedRows(id); !reflect.DeepEqual(after, rows) {
				t.Errorf("a stale store changed the rows:\n%v\nwas\n%v", after, rows)
			}
		})
	}
}

// Criterion 3.
func TestOfStoresAtOnceFromOneVersionExactlyOneSucceeds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	v := e.advanceToAI(id, host)

	const calls = 6
	moves := make([]gameservice.AIMove, calls)
	for i := range moves {
		turn, err := e.svc.ReadAITurn(t.Context(), id)
		if err != nil || !turn.Due || turn.Game.Version != v.Version {
			t.Fatalf("ReadAITurn: Due %v at version %d, %v; want true at %d", turn.Due, turn.Game.Version, err, v.Version)
		}
		if moves[i], err = e.svc.ChooseAIMove(turn); err != nil {
			t.Fatalf("ChooseAIMove: %v", err)
		}
	}
	outs := together(calls, func(i int) outcome {
		c, err := e.svc.StoreAIMove(t.Context(), moves[i], time.Now())
		return outcome{c, err}
	})
	requireOneWinner(t, outs, v.Version)
	if got := e.view(id, host).Version; got != v.Version+1 {
		t.Fatalf("version %d, want %d", got, v.Version+1)
	}
}

// Criterion 4: no AI is to act.
func TestReadAITurnSaysNoAIIsToAct(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	requireNotDue := func(what string, id storage.GameID) {
		t.Helper()
		turn, err := e.svc.ReadAITurn(t.Context(), id)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if turn.Due {
			t.Errorf("%s: an AI is said to be due", what)
		}
	}

	pregame, host := e.pregame()
	for range engine.Seats - 1 {
		e.table(pregame, host, engine.AddAI{AI: ai.Default()})
	}
	e.table(pregame, host, engine.SetReady{Ready: true})
	requireNotDue("a full, ready game not started", pregame)

	id, users := e.started(1)
	e.advanceToHuman(id, users[0])
	requireNotDue("a human's turn", id)

	requireNotDue("a finished game", e.copyWith(0, e.user()))
}

// Criterion 4: a game that does not exist.
func TestAReadOrAStoreOfAMissingGameReturnsErrNoGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, err := e.svc.ReadAITurn(t.Context(), missingGame); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("ReadAITurn: got %v, want ErrNoGame", err)
	}

	id, users := e.started(1)
	v := e.advanceToAI(id, users[0])
	turn, err := e.svc.ReadAITurn(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	move, err := e.svc.ChooseAIMove(turn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Delete(t.Context(), id, users[0], v.Version, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StoreAIMove(t.Context(), move, time.Now()); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("StoreAIMove: got %v, want ErrNoGame", err)
	}
}

type panickingPlayer struct{}

func (panickingPlayer) Bid(engine.BiddingView, *mathrand.Rand) int { panic("no bid") }
func (panickingPlayer) ChooseTrump(engine.TrumpSelectionView, *mathrand.Rand) engine.Trump {
	panic("no trump")
}
func (panickingPlayer) PlayCard(engine.PlayingView, *mathrand.Rand) engine.Card { panic("no card") }

type illegalPlayer struct{}

func (illegalPlayer) Bid(engine.BiddingView, *mathrand.Rand) int { return -1 }
func (illegalPlayer) ChooseTrump(engine.TrumpSelectionView, *mathrand.Rand) engine.Trump {
	return engine.Trump(99)
}
func (illegalPlayer) PlayCard(engine.PlayingView, *mathrand.Rand) engine.Card {
	return engine.Card{Rank: 99, Suit: 99}
}

// errorCount is a log handler that counts the errors.
type errorCount struct{ n *atomic.Int64 }

func (errorCount) Enabled(context.Context, slog.Level) bool { return true }
func (c errorCount) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		c.n.Add(1)
	}
	return nil
}
func (c errorCount) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c errorCount) WithGroup(string) slog.Handler      { return c }

// Criterion 5.
func TestAFailingPlayersFaultIsLoggedOnceWhenItsMoveIsStored(t *testing.T) {
	t.Parallel()
	for name, player := range map[string]ai.Player{"a panic": panickingPlayer{}, "an illegal move": illegalPlayer{}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t, firstAllowed{})
			var logged atomic.Int64
			faulty := gameservice.New(e.pool, slog.New(errorCount{&logged}), player)
			id, users := e.started(1)
			host := users[0]
			// Enough moves to pass through the bidding, the trump and cards.
			for i := range 12 {
				v := e.advanceToAI(id, host)
				turn, err := faulty.ReadAITurn(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				before := logged.Load()
				move, err := faulty.ChooseAIMove(turn)
				if err != nil {
					t.Fatalf("move %d: ChooseAIMove: %v", i, err)
				}
				if n := logged.Load() - before; n != 0 {
					t.Fatalf("move %d: %d errors logged before the store", i, n)
				}
				c, err := faulty.StoreAIMove(t.Context(), move, time.Now())
				if err != nil {
					t.Fatalf("move %d: StoreAIMove: %v", i, err)
				}
				if len(c.Events) == 0 || c.Version != v.Version+1 {
					t.Fatalf("move %d: no move was stored: %+v", i, c)
				}
				if n := logged.Load() - before; n != 1 {
					t.Fatalf("move %d: %d errors logged for a stored move, want 1", i, n)
				}
				// A second store of it is stale, and logs no fault.
				_, err = faulty.StoreAIMove(t.Context(), move, time.Now())
				requireConflict(t, err)
				if n := logged.Load() - before; n != 1 {
					t.Fatalf("move %d: %d errors logged after a stale store, want 1", i, n)
				}
			}
		})
	}
}
