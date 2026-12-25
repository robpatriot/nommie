package lobbystream_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/lobbystream"
)

// The hub's reads take the permits it was given: with every one held elsewhere
// it starts no query, and it goes on once one is free.

const permitCount = 2

// otherReads are reads outside the hub that hold permits until let go.
type otherReads struct {
	permits *liveness.Permits
	let     chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
}

func newOtherReads() *otherReads {
	return &otherReads{permits: liveness.NewPermits(permitCount), let: make(chan struct{})}
}

func (o *otherReads) takeAll() {
	for range permitCount {
		o.wg.Go(func() {
			// Ignores its context, so that it holds its permit until let go.
			_, _ = liveness.Read(context.Background(), o.permits, func(context.Context) (struct{}, error) {
				<-o.let
				return struct{}{}, nil
			})
		})
	}
	synctest.Wait()
}

func (o *otherReads) release() {
	o.once.Do(func() { close(o.let) })
	o.wg.Wait()
}

// newSharingEnv runs, until the test ends, a hub given the permits the other
// reads use.
func newSharingEnv(t *testing.T, o *otherReads) *env {
	t.Helper()
	e := &env{
		t:        t,
		games:    &fakeGames{},
		notifier: &fakeNotifier{ch: make(chan struct{}, 1)},
		stopping: make(chan struct{}),
		ran:      make(chan struct{}),
	}
	e.games.set(game(5, false, human(2)))
	e.hub = lobbystream.New(e.games, e.notifier, o.permits, e.stopping, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var ctx context.Context
	ctx, e.cancel = context.WithCancel(context.Background())
	go func() {
		defer close(e.ran)
		e.hub.Run(ctx)
	}()
	t.Cleanup(func() {
		e.cancel()
		<-e.ran
	})
	synctest.Wait()
	return e
}

func TestTheHubsFirstReadWaitsForAPermit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOtherReads()
		defer o.release()
		e := newSharingEnv(t, o)
		o.takeAll()

		s := e.open(1, "")
		wait(readLimit - justUnder)
		s.requireOpen()
		requireReads(t, e.games, 0)
		if sent := s.sink.messages(); len(sent) != 0 {
			t.Fatalf("sent %+v with no read made", sent)
		}

		o.release()
		synctest.Wait()
		requireReads(t, e.games, 1)
		if got := s.sink.last(t); got.join != "[5]" {
			t.Errorf("once a permit was free the stream was sent %+v", got)
		}
		s.requireOpen()
	})
}

func TestTheHubsLaterReadsWaitForAPermit(t *testing.T) {
	for _, tc := range []struct {
		name string
		// bring makes a read due and lets part of its three seconds pass.
		bring func(e *env)
	}{
		{"after an announcement", func(e *env) {
			wait(gap)
			e.notifier.announce()
			wait(2 * time.Second)
		}},
		{"after the silence", func(*env) { wait(silence + 2*time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := newOtherReads()
				defer o.release()
				e := newSharingEnv(t, o)
				s := e.open(1, "")
				requireReads(t, e.games, 1)
				o.takeAll()

				e.games.set(game(6, false, human(2)), game(5, false, human(2)))
				tc.bring(e)
				s.requireOpen()
				requireReads(t, e.games, 1)

				o.release()
				synctest.Wait()
				requireReads(t, e.games, 2)
				if got := s.sink.last(t); got.join != "[6 5]" {
					t.Errorf("once a permit was free the stream was sent %+v", got)
				}
			})
		})
	}
}
