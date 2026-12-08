package gamestream_test

import (
	"slices"
	"testing"
	"testing/synctest"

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

func TestOpeningOnAGameWithNoAIDueHasNoMoveMade(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		if got := h.aiTurns.games(); len(got) != 0 {
			t.Fatalf("the games handed over were %v, want none", got)
		}
	})
}

// A stream looks only when it opens: a game that later shows an AI to act, or
// one that keeps showing it, is not handed over again.
func TestAStreamLooksForAnAIMoveOnlyWhenItOpens(t *testing.T) {
	t.Parallel()
	t.Run("due only later", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := open(t, 5, 0)
			defer h.end()
			h.games.setAIDue(true)
			h.games.bump(1)
			h.wake()
			h.pass(silence)
			h.expect(snap(5), snap(6), beat(6))
			if got := h.aiTurns.games(); len(got) != 0 {
				t.Fatalf("the games handed over were %v, want none", got)
			}
		})
	})
	t.Run("due at the opening", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := setup(t, 5)
			h.games.setAIDue(true)
			h.start(0)
			defer h.end()
			h.games.bump(1)
			h.wake()
			h.games.bump(1)
			h.wake()
			h.pass(silence)
			if got := h.aiTurns.games(); len(got) != 1 {
				t.Fatalf("the games handed over were %v, want one hand-over", got)
			}
		})
	})
}
