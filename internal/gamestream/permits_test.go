package gamestream_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/gamestream"
	"github.com/robpatriot/nommie/internal/liveness"
)

// The reads of a game stream take the permits it was given: with every one
// held elsewhere it starts no query, and it goes on once one is free.

const permitCount = 2

// otherReads are reads outside the stream that hold permits until let go.
type otherReads struct {
	permits *liveness.Permits
	let     chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
}

func newOtherReads() *otherReads {
	return &otherReads{permits: liveness.NewPermits(permitCount), let: make(chan struct{})}
}

// take starts n of them. Those that find no permit free wait for one.
func (o *otherReads) take(n int) {
	for range n {
		o.wg.Go(func() {
			// Ignores its context, so that it holds its permit until let go.
			_, _ = liveness.Read(context.Background(), o.permits, func(context.Context) (struct{}, error) {
				<-o.let
				return struct{}{}, nil
			})
		})
	}
}

func (o *otherReads) release() {
	o.once.Do(func() { close(o.let) })
	o.wg.Wait()
}

// startSharing opens the harness's stream with the permits the other reads
// use.
func (h *harness) startSharing(o *otherReads, lastVersion int64) {
	streams := gamestream.New(h.games, h.notifier, h.aiTurns, o.permits, h.stopping)
	h.begin = time.Now()
	go func() {
		err := streams.Run(h.ctx, gameID, playerID, lastVersion, h.sink)
		h.endedAt = time.Now()
		h.done <- err
	}()
	synctest.Wait()
}

func (h *harness) queries() (views, versions int) {
	h.games.mu.Lock()
	defer h.games.mu.Unlock()
	return h.games.views, h.games.reads
}

func (h *harness) requireQueries(views, versions int) {
	h.t.Helper()
	if v, r := h.queries(); v != views || r != versions {
		h.t.Fatalf("%d views and %d version reads, want %d and %d", v, r, views, versions)
	}
}

func TestTheOpeningReadWaitsForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		o := newOtherReads()
		defer o.release()
		o.take(permitCount)
		synctest.Wait()

		h.startSharing(o, 0)
		defer h.end()
		h.pass(readLimit - justUnder)
		h.mustBeOpen()
		h.requireQueries(0, 0)
		h.expect()

		o.release()
		synctest.Wait()
		h.requireQueries(1, 0)
		h.expect(snap(5))
	})
}

func TestTheReadAfterAnAnnouncementWaitsForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		o := newOtherReads()
		defer o.release()
		h.startSharing(o, 0)
		defer h.end()
		o.take(permitCount)
		synctest.Wait()

		h.games.bump(1)
		h.wake()
		h.pass(2 * time.Second)
		h.requireQueries(1, 0)
		h.expect(snap(5))

		o.release()
		synctest.Wait()
		h.requireQueries(2, 0)
		h.expect(snap(5), snap(6))
		h.mustBeOpen()
	})
}

func TestTheCheckAfterTheSilenceWaitsForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		o := newOtherReads()
		defer o.release()
		h.startSharing(o, 0)
		defer h.end()
		o.take(permitCount)
		synctest.Wait()

		h.pass(silence + 2*time.Second)
		h.requireQueries(1, 0)
		h.expect(snap(5))

		o.release()
		synctest.Wait()
		h.requireQueries(1, 1)
		h.expect(snap(5), beat(5))
		h.mustBeOpen()
	})
}

// The view that follows a check which found a change is a read of its own, and
// waits like any other.
func TestTheViewAfterTheCheckWaitsForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		o := newOtherReads()
		defer o.release()
		h.games.onVersion = func(context.Context, int) error {
			time.Sleep(time.Second)
			return nil
		}
		h.startSharing(o, 0)
		defer h.end()

		h.games.bump(1)
		h.pass(silence)
		// The check is under way and holds one permit: the others take the
		// rest, and the last of them waits for the check's.
		o.take(permitCount)
		synctest.Wait()
		h.pass(2 * time.Second)
		h.requireQueries(1, 1)
		h.expect(snap(5))

		o.release()
		synctest.Wait()
		h.requireQueries(2, 1)
		h.expect(snap(5), snap(6))
		h.mustBeOpen()
	})
}

func TestAStreamThatNeverGetsAPermitTimesOut(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		o := newOtherReads()
		defer o.release()
		o.take(permitCount)
		synctest.Wait()

		h.startSharing(o, 0)
		defer h.end()
		h.pass(readLimit)
		if err := h.result(); !errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
		}
		h.requireQueries(0, 0)
		h.expect()
		h.watchEnded()
	})
}
