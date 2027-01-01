package lobbystream_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// How the lobby's stream keeps up with changes and comes through a slow read
// or a stopping server (docs/live-updates.md).

// timed is a message's kind and how long after the start it was sent.
type timed struct {
	kind  string
	after time.Duration
}

func timesSince(start time.Time, sent []message) []timed {
	out := make([]timed, len(sent))
	for i, m := range sent {
		out[i] = timed{m.kind, m.at.Sub(start)}
	}
	return out
}

// Only a message starts a stream's ten seconds of silence again: a read by the
// hub that changes nothing for the person leaves the heartbeat due when it
// was, and lists put it off to ten seconds after themselves. Before the lists
// the hub's own timed read, due at 14 s, is at another instant than the
// heartbeat, so neither is taken for the other.
func TestOnlyAMessageRestartsTheSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		full := game(7, false, human(2), human(3), human(4), human(5))
		e := newEnv(t, full, game(5, false, human(2)))
		start := time.Now()
		s := e.open(1, "")

		// At 4 s, a change the person is not shown.
		wait(4 * time.Second)
		renamed := full
		renamed.Name = "another name"
		e.games.set(renamed, game(5, false, human(2)))
		e.notifier.announce()
		synctest.Wait()
		requireReads(t, e.games, 2)

		// At 16 s, one they are shown.
		wait(12 * time.Second)
		e.games.set(renamed, game(6, false, human(2)), game(5, false, human(2)))
		e.notifier.announce()
		synctest.Wait()

		wait(silence)
		want := []timed{
			{"lists", 0},
			{"heartbeat", silence},
			{"lists", 16 * time.Second},
			{"heartbeat", 16*time.Second + silence},
		}
		if got := timesSince(start, s.sink.messages()); !slices.Equal(got, want) {
			t.Errorf("the stream sent %v, want %v", got, want)
		}
	})
}

// A change announced while the hub is reading, and missed by that read, is
// sent by another read, which begins one second after the first began.
func TestAChangeThatLandsDuringAReadBringsAnother(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		e.games.onAnswer = func(n int) {
			if n == 1 {
				time.Sleep(gap / 2)
			}
		}

		start := time.Now()
		s := e.open(1, "")
		requireReads(t, e.games, 1)
		wait(gap / 5)
		e.games.set(game(6, false, human(2)), game(5, false, human(2)))
		e.notifier.announce()

		wait(2 * gap)
		sent := s.sink.messages()
		want := []timed{{"lists", gap / 2}, {"lists", gap}}
		if got := timesSince(start, sent); !slices.Equal(got, want) {
			t.Fatalf("the stream sent %v, want %v", got, want)
		}
		if sent[0].join != "[5]" || sent[1].join != "[6 5]" {
			t.Errorf("the stream was sent the games to join %s then %s, want [5] then [6 5]", sent[0].join, sent[1].join)
		}
		reads := e.games.readTimes()
		if len(reads) != 2 || reads[1].Sub(reads[0]) != gap {
			t.Errorf("the reads began at %v, want two, a second apart", reads)
		}
	})
}

// A stream still waiting for its first read when the server stops ends at
// once with no error, though that read has not answered.
func TestAStreamWaitingForItsFirstReadEndsCleanlyAsTheServerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, game(5, false, human(2)))
		release := make(chan struct{})
		// Before the hub's end, which waits for the read.
		t.Cleanup(func() { close(release) })
		e.games.onRead = func(context.Context, int) error {
			<-release
			return nil
		}
		s := e.open(1, "")
		requireReads(t, e.games, 1)
		s.requireOpen()

		close(e.stopping)
		synctest.Wait()
		if err := s.ended(); err != nil {
			t.Errorf("the stream ended with %v, want nil", err)
		}
		if sent := s.sink.messages(); len(sent) != 0 {
			t.Errorf("the stream sent %+v with its read unanswered", sent)
		}
	})
}
