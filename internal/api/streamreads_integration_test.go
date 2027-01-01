//go:build integration

package api_test

import (
	"context"
	"sync"
	"testing"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/liveness"
)

// holdEveryPermit takes all n permits with reads that stay in their queries,
// as streams' reads would, until the test ends.
func holdEveryPermit(t *testing.T, permits *liveness.Permits, n int) {
	t.Helper()
	let := make(chan struct{})
	held := make(chan struct{}, n)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		close(let)
		wg.Wait()
	})
	for range n {
		wg.Go(func() {
			// Ignores its context, so that the read's time running out does
			// not give the permit back.
			_, _ = liveness.Read(context.Background(), permits, func(context.Context) (struct{}, error) {
				held <- struct{}{}
				<-let
				return struct{}{}, nil
			})
		})
	}
	for range n {
		select {
		case <-held:
		case <-t.Context().Done():
			t.Fatal("the test ended before every permit was held")
		}
	}
}

// With every permit held, a call that reads the database and one that writes
// it still succeed.
func TestCallsSucceedWhileEveryStreamPermitIsHeld(t *testing.T) {
	t.Parallel()
	const n = 2
	reads := liveness.NewPermits(n)
	g := newGameEnvWith(t, func(cfg *api.Config) { cfg.StreamReads = reads })
	tb := g.startedTable("Ann", "Bo", "Cy", "Di")

	holdEveryPermit(t, reads, n)

	// GetGame.
	s := tb.seats[0].game(tb.id)
	actor, mine := tb.toAct(s)
	// A move, taken from what GetGame offered.
	made := tb.move(actor, mine, -1)
	if made.version <= s.GetVersion() {
		t.Errorf("the move answered version %d, want one after %d", made.version, s.GetVersion())
	}
	if got := actor.current(tb.id); got != made.version {
		t.Errorf("GetGame then gave version %d, want %d", got, made.version)
	}
}
