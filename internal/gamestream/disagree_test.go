package gamestream_test

import (
	"context"
	"testing"
	"testing/synctest"
)

// After a silence the stream reads the version and, finding it moved on, the
// game. If the game read whole is older than what the caller holds, it is not
// sent: the versions never go down. The stream must still give its sign of
// life and go on checking.
func TestAVersionAheadOfTheGameReadStillGetsAHeartbeat(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.mu.Lock()
		h.games.version = 6
		h.games.onView = func(context.Context, int) error {
			h.games.set(4)
			return nil
		}
		h.games.mu.Unlock()

		h.pass(silence)
		h.expect(snap(5), beat(5))
		h.mustBeOpen()
		h.pass(silence)
		h.expect(snap(5), beat(5), beat(5))

		// An announcement that finds the older game does not send it either,
		// and a newer one is sent as ever.
		h.games.mu.Lock()
		h.games.onView = nil
		h.games.mu.Unlock()
		h.wake()
		h.expect(snap(5), beat(5), beat(5))
		h.games.set(6)
		h.wake()
		h.expect(snap(5), beat(5), beat(5), snap(6))
	})
}
