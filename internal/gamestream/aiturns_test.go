package gamestream_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/liveness"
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

// The opening's hand-over counts, so later silences add none.
func TestTheOpeningCountsAsTheHandOverOfItsVersion(t *testing.T) {
	t.Parallel()
	for _, last := range []int64{0, 5} {
		synctest.Test(t, func(t *testing.T) {
			h := setup(t, 5)
			h.games.setAIDue(true)
			h.start(last)
			defer h.end()
			h.handed(1)
			h.pass(2 * silence)
			h.handed(1)
		})
	}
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

// With no AI to act nothing is handed over at any silence check.
func TestNothingIsHandedOverWhenNoAIIsToAct(t *testing.T) {
	t.Parallel()
	t.Run("version unchanged", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := open(t, 5, 0)
			defer h.end()
			h.pass(3 * silence)
			h.expect(snap(5), beat(5), beat(5), beat(5))
			h.handed(0)
		})
	})
	t.Run("unannounced change", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := open(t, 5, 0)
			defer h.end()
			h.games.bump(1)
			h.pass(silence)
			h.expect(snap(5), snap(6))
			h.handed(0)
			h.pass(2 * silence)
			h.handed(0)
		})
	})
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

// A check that ends the stream hands nothing over, even when an
// AI was to act in the game the stream held.
func TestACheckThatEndsTheStreamHandsNothingOver(t *testing.T) {
	t.Parallel()
	boom := errors.New("the database refused")
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		ready func(h *harness)
		check func(t *testing.T, h *harness, err error)
	}{
		{
			name:  "the game is gone",
			ready: func(h *harness) { h.games.remove() },
			check: func(t *testing.T, h *harness, err error) {
				if err != nil {
					t.Fatalf("the stream ended with %v, want no error", err)
				}
				h.expect(snap(5), snap(6), deleted)
			},
		},
		{
			name: "the read fails",
			setup: func(h *harness) {
				h.games.onVersion = func(context.Context, int) error { return boom }
			},
			check: func(t *testing.T, h *harness, err error) {
				if !errors.Is(err, boom) {
					t.Fatalf("the stream ended with %v, want the read's error", err)
				}
				h.expect(snap(5), snap(6))
			},
		},
		{
			name:  "the read outlasts three seconds",
			setup: func(h *harness) { h.games.onVersion = blockUntilDone },
			check: func(t *testing.T, h *harness, err error) {
				if !errors.Is(err, liveness.ErrReadTimeout) {
					t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
				}
				h.expect(snap(5), snap(6))
			},
		},
		{
			name: "the sink fails for the check's heartbeat",
			setup: func(h *harness) {
				h.sink.before = func(m message) error {
					if m.kind == "heartbeat" {
						return boom
					}
					return nil
				}
			},
			check: func(t *testing.T, h *harness, err error) {
				if !errors.Is(err, boom) {
					t.Fatalf("the stream ended with %v, want the sink's error", err)
				}
				h.expect(snap(5), snap(6))
			},
		},
		{
			name: "the sink fails for a snapshot the check found",
			setup: func(h *harness) {
				h.sink.before = func(m message) error {
					if m == snap(7) {
						return boom
					}
					return nil
				}
			},
			ready: func(h *harness) { h.games.bump(1) },
			check: func(t *testing.T, h *harness, err error) {
				if !errors.Is(err, boom) {
					t.Fatalf("the stream ended with %v, want the sink's error", err)
				}
				h.expect(snap(5), snap(6))
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, 5)
				if tc.setup != nil {
					tc.setup(h)
				}
				h.start(0)
				defer h.end()
				// The stream learns by an announcement that an AI is to act.
				h.games.setAIDue(true)
				h.games.bump(1)
				h.wake()
				h.handed(0)
				if tc.ready != nil {
					tc.ready(h)
				}
				h.pass(silence + readLimit)
				err := h.result()
				tc.check(t, h, err)
				h.handed(0)
				h.pass(2 * silence)
				h.handed(0)
			})
		})
	}
}
