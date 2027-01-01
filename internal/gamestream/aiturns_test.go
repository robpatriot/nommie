package gamestream_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/storage"
)

// A stream opening on a game in which an AI is to act has the move made.
func TestOpeningOnAGameWithAnAIDueHasTheMoveMade(t *testing.T) {
	t.Parallel()
	for _, last := range []int64{0, 5} {
		synctest.Test(t, func(t *testing.T) {
			h := setup(t, 5)
			h.games.setAIDue(true)
			h.start(last)
			defer h.end()
			if got, want := h.aiTurns.games(), []storage.GameID{gameID}; !slices.Equal(got, want) {
				t.Fatalf("the games handed over were %v, want %v (last version %d)", got, want, last)
			}
		})
	}
}

// handed requires the game to have been handed over n times.
func (h *harness) handed(n int) {
	h.t.Helper()
	got := h.aiTurns.games()
	if len(got) != n {
		h.t.Fatalf("the games handed over were %v, want %d hand-overs", got, n)
	}
	for _, id := range got {
		if id != gameID {
			h.t.Fatalf("the games handed over were %v, want only game %d", got, gameID)
		}
	}
}

// An unannounced change that leaves an AI to act is handed
// over at the silence check, once for each version.
func TestAnUnannouncedChangeToAnAITurnIsHandedOverAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.setAIDue(true)
		h.games.bump(1)
		h.pass(silence - justUnder)
		h.handed(0)
		h.pass(justUnder)
		h.expect(snap(5), snap(6))
		h.handed(1)
		// Two further silences with the game unchanged.
		h.pass(2 * silence)
		h.expect(snap(5), snap(6), beat(6), beat(6))
		h.handed(1)
	})
}

// An announced change is not handed over when announced but
// at the silence that follows, when the stream sends a heartbeat.
func TestAnAnnouncedChangeToAnAITurnIsHandedOverAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.setAIDue(true)
		h.games.bump(1)
		h.wake()
		h.expect(snap(5), snap(6))
		h.handed(0)
		h.pass(silence - justUnder)
		h.handed(0)
		h.pass(justUnder)
		h.expect(snap(5), snap(6), beat(6))
		h.handed(1)
		h.pass(2 * silence)
		h.expect(snap(5), snap(6), beat(6), beat(6), beat(6))
		h.handed(1)
	})
}

// After the opening's hand-over a later version with an AI to act
// is handed over again, at the silence that follows its snapshot.
func TestALaterVersionWithAnAIToActIsHandedOverAgain(t *testing.T) {
	t.Parallel()
	for _, last := range []int64{0, 5} {
		synctest.Test(t, func(t *testing.T) {
			h := setup(t, 5)
			h.games.setAIDue(true)
			h.start(last)
			defer h.end()
			h.handed(1)
			h.games.bump(1)
			h.wake()
			h.handed(1)
			h.pass(silence)
			h.handed(2)
		})
	}
}

// A run of AI moves that proceeds is left alone.
func TestARunOfAIMovesThatProceedsIsLeftAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.setAIDue(true)
		h.games.bump(1)
		h.wake()
		h.pass(5 * time.Second)
		h.games.setAIDue(false)
		h.games.bump(1)
		h.wake()
		h.expect(snap(5), snap(6), snap(7))
		h.pass(silence)
		h.expect(snap(5), snap(6), snap(7), beat(7))
		h.handed(0)
	})
}
