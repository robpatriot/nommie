package liveness_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/liveness"
)

// R1: a caller whose own time runs out while its query runs is told so, and not
// that the read took too long.
func TestACallerWhoseDeadlineFallsDuringTheQueryGetsItsOwnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const deadline = readLimit / 2
		ctx, cancel := context.WithTimeout(t.Context(), deadline)
		defer cancel()

		called := false
		out := begin(ctx, liveness.NewPermits(1), func(ctx context.Context) (int, error) {
			called = true
			<-ctx.Done()
			return 0, ctx.Err()
		})
		pass(deadline)

		r, ok := arrived(out)
		if !ok {
			t.Fatalf("the read still runs after its caller's %v", time.Duration(deadline))
		}
		if !called {
			t.Fatal("the query was not called")
		}
		if !errors.Is(r.err, context.DeadlineExceeded) || errors.Is(r.err, liveness.ErrReadTimeout) {
			t.Errorf("the read failed with %v, want the caller's context.DeadlineExceeded", r.err)
		}
	})
}
