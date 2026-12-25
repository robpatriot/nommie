package userstream_test

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/userstream"
)

// The reads of a user stream take the permits it was given: with every one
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
func (h *harness) startSharing(o *otherReads) {
	streams := userstream.New(h.games, h.accounts, h.notifier, o.permits, h.stopping)
	h.begin = time.Now()
	go func() {
		err := streams.Run(h.ctx, playerID, "", h.sink)
		h.endedAt = time.Now()
		h.done <- err
	}()
	synctest.Wait()
}

// queries returns how many reads of the account and of the list have begun.
func (h *harness) queries() (accounts, lists int) {
	h.accounts.mu.Lock()
	accounts = h.accounts.reads
	h.accounts.mu.Unlock()
	h.games.mu.Lock()
	lists = h.games.reads
	h.games.mu.Unlock()
	return accounts, lists
}

func (h *harness) requireQueries(accounts, lists int) {
	h.t.Helper()
	if a, l := h.queries(); a != accounts || l != lists {
		h.t.Fatalf("%d account reads and %d list reads, want %d and %d", a, l, accounts, lists)
	}
}

func (h *harness) requireLastList(games string) {
	h.t.Helper()
	sent := h.sent()
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].kind == "waiting" {
			if sent[i].games != games {
				h.t.Fatalf("the latest list sent is %s, want %s", sent[i].games, games)
			}
			return
		}
	}
	h.t.Fatalf("no list was sent: %v", sent)
}

func TestTheOpeningReadsWaitForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		o := newOtherReads()
		defer o.release()
		o.take(permitCount)
		synctest.Wait()

		h.startSharing(o)
		defer h.end()
		h.pass(readLimit - justUnder)
		h.mustBeOpen()
		h.requireQueries(0, 0)
		if got := h.sink.messages(); len(got) != 0 {
			t.Fatalf("sent %v with no read made", got)
		}

		o.release()
		synctest.Wait()
		h.requireQueries(1, 1)
		h.requireLastList("[1]")
		h.mustBeOpen()
	})
}

// The list's read, which follows the account's, takes a permit of its own.
func TestTheListReadWaitsForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		o := newOtherReads()
		defer o.release()
		h.accounts.onRead = func(context.Context, int) error {
			time.Sleep(time.Second)
			return nil
		}
		h.startSharing(o)
		defer h.end()
		// The account's read is under way and holds one permit: the others
		// take the rest, and the last of them waits for the account's.
		o.take(permitCount)
		synctest.Wait()
		h.pass(2 * time.Second)
		h.requireQueries(1, 0)

		o.release()
		synctest.Wait()
		h.requireQueries(1, 1)
		h.requireLastList("[1]")
		h.mustBeOpen()
	})
}

func TestTheReadsAfterAnAnnouncementWaitForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		o := newOtherReads()
		defer o.release()
		h.startSharing(o)
		defer h.end()
		accounts, lists := h.queries()
		o.take(permitCount)
		synctest.Wait()

		h.games.set(list{1, 2})
		h.wake()
		h.pass(2 * time.Second)
		h.requireQueries(accounts, lists)
		h.requireLastList("[1]")

		o.release()
		synctest.Wait()
		h.requireLastList("[1 2]")
		h.mustBeOpen()
	})
}

func TestTheReadsAfterTheSilenceWaitForAPermit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		o := newOtherReads()
		defer o.release()
		h.startSharing(o)
		defer h.end()
		accounts, lists := h.queries()
		o.take(permitCount)
		synctest.Wait()

		h.games.set(list{1, 2})
		h.pass(silence + 2*time.Second)
		h.requireQueries(accounts, lists)
		h.requireLastList("[1]")

		o.release()
		synctest.Wait()
		h.requireLastList("[1 2]")
		h.mustBeOpen()
	})
}
