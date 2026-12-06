package gamestream_test

import (
	"context"
	"testing"
	"testing/synctest"
)

// After a silence the stream reads the version and, finding it moved on, the
// game. If the game read whole is no newer than what the caller holds, there
// is nothing new to send, and the stream must still give its sign of life
// and go on checking.
func TestAVersionAheadOfTheGameReadStillGetsAHeartbeat(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.mu.Lock()
		h.games.version = 6
		h.games.onView = func(context.Context, int) error {
			h.games.set(5)
			return nil
		}
		h.games.mu.Unlock()

		h.pass(silence)
		h.expect(snap(5), beat(5))
		h.mustBeOpen()
		h.pass(silence)
		h.expect(snap(5), beat(5), beat(5))
	})
}
