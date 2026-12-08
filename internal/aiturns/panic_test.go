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

// panicking is a game service that panics on every use.
type panicking struct{}

func (panicking) AIMove(context.Context, storage.GameID, time.Time) (gameservice.Change, error) {
	panic("the move went wrong")
}

func (panicking) StartedWithAI(context.Context) ([]storage.GameID, error) {
	panic("the list went wrong")
}

type silent struct{}

func (silent) GameChanged(context.Context, storage.GameID, []engine.PlayerID) error { return nil }

// A task runs outside any call, where nothing else would catch a panic and
// it would end the process. The runner logs it and carries on.
func TestAPanicInATaskIsLoggedAndEndsOnlyThatTask(t *testing.T) {
	var logs bytes.Buffer
	runner := aiturns.New(panicking{}, silent{}, slog.New(slog.NewTextHandler(&logs, nil)))

	runner.Play(t.Context(), 1)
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
		runner := aiturns.New(panicking{}, silent{}, slog.New(slog.DiscardHandler))
		if err := runner.Stop(ended); err != nil {
			t.Fatalf("stopping with nothing in hand: %v", err)
		}
	}
}
