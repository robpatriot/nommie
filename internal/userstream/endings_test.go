package userstream_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/robpatriot/nommie/internal/liveness"
)

// A read that hangs is cut at three seconds, and one that fails ends the stream
// with its error. Either way the watch ends.
func TestAReadThatFailsOrHangsEndsTheStream(t *testing.T) {
	t.Parallel()
	boom := errors.New("the database refused")
	// afterTheFirst answers the opening's read and gives every later one to then.
	afterTheFirst := func(then func(context.Context, int) error) func(context.Context, int) error {
		return func(ctx context.Context, n int) error {
			if n == 1 {
				return nil
			}
			return then(ctx, n)
		}
	}
	fail := func(context.Context, int) error { return boom }
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		run   func(h *harness) // brings on the read that fails or hangs
		hangs bool
		sent  int // messages sent, the opening account included
	}{
		{
			name:  "the opening's read of the account hangs",
			setup: func(h *harness) { h.accounts.onRead = blockUntilDone },
			run:   func(*harness) {},
			hangs: true,
			sent:  0,
		},
		{
			name:  "the opening's read of the list fails",
			setup: func(h *harness) { h.games.onRead = fail },
			run:   func(*harness) {},
			sent:  1,
		},
		{
			name:  "a later read of the list hangs",
			setup: func(h *harness) { h.games.onRead = afterTheFirst(blockUntilDone) },
			run:   func(h *harness) { h.wake() },
			hangs: true,
			sent:  2,
		},
		{
			name:  "a later read of the account fails",
			setup: func(h *harness) { h.accounts.onRead = afterTheFirst(fail) },
			run:   func(h *harness) { h.pass(silence) },
			sent:  2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				tc.setup(h)
				h.start("")
				defer h.end()
				tc.run(h)
				want := boom
				if tc.hangs {
					want = liveness.ErrReadTimeout
					h.pass(readLimit - justUnder)
					h.mustBeOpen()
					h.pass(justUnder)
				}
				err := h.result()
				if !errors.Is(err, want) {
					t.Fatalf("the stream ended with %v, want %v", err, want)
				}
				if !tc.hangs && errors.Is(err, liveness.ErrReadTimeout) {
					t.Errorf("the error %v is taken for a timeout", err)
				}
				if got := h.sink.messages(); len(got) != tc.sent {
					t.Errorf("sent %v, want %d messages", got, tc.sent)
				}
				h.watchEnded()
			})
		})
	}
}
