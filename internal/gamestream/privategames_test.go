package gamestream_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/robpatriot/nommie/internal/gameservice"
)

// A removal that nothing announces still ends the removed person's stream, at
// the check that follows a silence.
func TestAPersonShutOutUnannouncedHasTheStreamEndedAtTheNextCheck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.onView = func(_ context.Context, n int) error {
			if n > 1 {
				return gameservice.ErrLocked
			}
			return nil
		}
		h.start(0)
		defer h.end()
		h.expect(snap(5))

		// The removal moves the version on.
		h.games.set(6)
		h.pass(silence)
		if err := h.result(); !errors.Is(err, gameservice.ErrLocked) {
			t.Errorf("the stream ended with %v, want ErrLocked", err)
		}
		h.expect(snap(5))
		h.watchEnded()
	})
}
