package aiturns_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/aiturns"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// oneMove answers the first attempt at a move with a change and finds no AI
// to act after it.
type oneMove struct {
	mu     sync.Mutex
	made   bool
	change gameservice.Change
}

func (o *oneMove) AIMove(context.Context, storage.GameID, time.Time) (gameservice.Change, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.made {
		return gameservice.Change{}, nil
	}
	o.made = true
	return o.change, nil
}

func (*oneMove) StartedWithAI(context.Context) ([]storage.GameID, error) { return nil, nil }

// named records the people each announcement named.
type named struct {
	mu     sync.Mutex
	waited [][]engine.PlayerID
}

func (n *named) GameChanged(_ context.Context, _ storage.GameID, waited []engine.PlayerID, _ bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.waited = append(n.waited, waited)
	return nil
}

// An AI's move changes whom the game waits on as a person's does, and no
// call's handler is there to say so.
func TestAnAIMoveIsAnnouncedWithThePeopleItsGameWaitedOn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		games := &oneMove{change: gameservice.Change{
			Version: 2,
			Events:  []engine.Event{engine.BidMade{}},
			Waited:  []engine.PlayerID{4, 9},
		}}
		notifier := &named{}
		runner := aiturns.New(games, notifier, slog.New(slog.NewTextHandler(io.Discard, nil)))

		runner.Play(context.Background(), 7)
		synctest.Wait()
		if err := runner.Stop(context.Background()); err != nil {
			t.Fatalf("Stop returned %v", err)
		}

		notifier.mu.Lock()
		defer notifier.mu.Unlock()
		if len(notifier.waited) != 1 || !slices.Equal(notifier.waited[0], []engine.PlayerID{4, 9}) {
			t.Errorf("the announcements named %v, want one naming [4 9]", notifier.waited)
		}
	})
}
