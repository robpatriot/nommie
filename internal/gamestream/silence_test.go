package gamestream_test

import (
	"testing"
	"testing/synctest"
	"time"
)

// The ten seconds of silence run from the last message. A wake-up that finds no
// change sends nothing and leaves the heartbeat due when it was; a snapshot
// puts it off to ten seconds after itself.
func TestOnlyAMessageRestartsTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.pass(6 * time.Second)
		for range 3 {
			h.wake()
		}
		h.expect(snap(5))
		h.pass(4*time.Second - justUnder)
		h.expect(snap(5))
		h.pass(justUnder)
		h.expect(snap(5), beat(5))

		h.pass(6 * time.Second)
		h.games.bump(1)
		h.wake()
		h.expect(snap(5), beat(5), snap(6))
		h.pass(silence - justUnder)
		h.expect(snap(5), beat(5), snap(6))
		h.pass(justUnder)
		h.expect(snap(5), beat(5), snap(6), beat(6))
	})
}
