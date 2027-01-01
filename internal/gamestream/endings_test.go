package gamestream_test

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
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		run   func(h *harness) // brings on the read that fails or hangs
		hangs bool
		sent  []message
	}{
		{
			name:  "the opening's read hangs",
			setup: func(h *harness) { h.games.onView = blockUntilDone },
			run:   func(*harness) {},
			hangs: true,
		},
		{
			name: "the read after an announcement fails",
			setup: func(h *harness) {
				h.games.onView = func(_ context.Context, n int) error {
					if n > 1 {
						return boom
					}
					return nil
				}
			},
			run:  func(h *harness) { h.wake() },
			sent: []message{snap(5)},
		},
		{
			name:  "the version's read after a silence hangs",
			setup: func(h *harness) { h.games.onVersion = blockUntilDone },
			run:   func(h *harness) { h.pass(silence) },
			hangs: true,
			sent:  []message{snap(5)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, 5)
				tc.setup(h)
				h.start(0)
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
				h.expect(tc.sent...)
				h.watchEnded()
			})
		})
	}
}

// A deleted game is said once and ends the stream with no error, however the
// stream comes to find it.
func TestADeletedGameIsSaidOnceAndEndsTheStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		last  int64
		first message
		find  func(h *harness)
	}{
		{"an announcement finds it", 0, snap(5), func(h *harness) { h.wake() }},
		{"the check after a silence finds it", 5, beat(5), func(h *harness) { h.pass(silence) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, 5, tc.last)
				defer h.end()
				h.games.remove()
				tc.find(h)
				if err := h.result(); err != nil {
					t.Fatalf("the stream ended with %v, want no error", err)
				}
				h.expect(tc.first, deleted)
				// Nothing follows.
				h.notifier.wake()
				h.pass(6 * silence)
				h.expect(tc.first, deleted)
				h.watchEnded()
			})
		})
	}
}
