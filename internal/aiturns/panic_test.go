package aiturns_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// panicking is a game service that panics on every use. It closes moving,
// if that is set, as a move begins, so it can then be asked for only one.
type panicking struct{ moving chan struct{} }

func (p panicking) ReadAITurn(context.Context, storage.GameID) (gameservice.AITurn, error) {
	if p.moving != nil {
		close(p.moving)
	}
	panic("the move went wrong")
}

func (panicking) ChooseAIMove(gameservice.AITurn) (gameservice.AIMove, error) {
	panic("the choice went wrong")
}

func (panicking) StoreAIMove(context.Context, gameservice.AIMove, time.Time) (gameservice.Change, error) {
	panic("the store went wrong")
}

func (panicking) StartedWithAI(context.Context) ([]storage.GameID, error) {
	panic("the list went wrong")
}

type silent struct{}

func (silent) GameChanged(context.Context, storage.GameID, []engine.PlayerID, bool) error { return nil }

// A task runs outside any call, where nothing else would catch a panic and
// it would end the process. The runner logs it and carries on.
func TestAPanicInATaskIsLoggedAndEndsOnlyThatTask(t *testing.T) {
	var logs bytes.Buffer
	moving := make(chan struct{})
	runner := aiturns.New(panicking{moving: moving}, silent{}, twoOfEach, slog.New(slog.NewTextHandler(&logs, nil)))

	runner.Play(t.Context(), 1)
	// Play returns before its move begins, and a runner stopped by then
	// begins none.
	<-moving
	runner.Recover(t.Context())
	if err := runner.Stop(t.Context()); err != nil {
		t.Fatalf("stopping after the panics: %v", err)
	}

	for _, want := range []string{"the move went wrong", "the list went wrong"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log does not hold the panic %q:\n%s", want, logs.String())
		}
	}
}

// With nothing in hand there is nothing to wait for, so a stop succeeds
// even when its time has already run out.
func TestStopWithAnEndedContextSucceedsWhenNothingIsInHand(t *testing.T) {
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	// Go chooses at random between two ready cases, so one try proves little.
	for range 50 {
		runner := aiturns.New(panicking{}, silent{}, twoOfEach, slog.New(slog.DiscardHandler))
		if err := runner.Stop(ended); err != nil {
			t.Fatalf("stopping with nothing in hand: %v", err)
		}
	}
}
