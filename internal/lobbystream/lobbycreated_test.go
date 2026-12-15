package lobbystream_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/storage"
)

// createdAt returns the game as created at the instant.
func createdAt(g storage.ListedGame, at time.Time) storage.ListedGame {
	g.Created = at
	return g
}

var created = time.Date(2022, 4, 5, 6, 7, 8, 123456000, time.UTC)

// Two reads that differ only in a game's creation time give lists with
// different tokens, in each of the three lists, and by any difference.
func TestADifferentCreationTimeGivesADifferentToken(t *testing.T) {
	cases := []struct {
		name  string
		game  storage.ListedGame
		other time.Time
	}{
		{"to join, an hour on", game(5, false, human(2)), created.Add(time.Hour)},
		{"to join, a microsecond on", game(5, false, human(2)), created.Add(time.Microsecond)},
		{"to join, a day back", game(5, false, human(2)), created.Add(-24 * time.Hour)},
		{"to watch", game(5, true, human(2), ai(), ai(), ai()), created.Add(time.Hour)},
		{"mine", game(5, false, human(1), human(2)), created.Add(time.Hour)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, createdAt(c.game, created))
				s := e.open(1, "")
				first := s.sink.last(t)
				if first.kind != "lists" {
					t.Fatalf("the stream opened with %+v", first)
				}

				e.games.set(createdAt(c.game, c.other))
				e.notifier.announce()
				wait(gap)
				got := s.sink.last(t)
				if got.kind != "lists" || got.token == first.token {
					t.Errorf("after the creation time alone changed the stream was sent %+v, want lists with a token other than %q", got, first.token)
				}

				// A stream opened with the old token is sent the lists, not a heartbeat.
				stale := e.open(1, first.token)
				if got := stale.sink.last(t); got.kind != "lists" {
					t.Errorf("a stream opened with the earlier token was sent %+v, want lists", got)
				}
			})
		})
	}
}

// A read repeated unchanged gives the same token: nothing is sent to a stream
// that holds it, and a stream opened with it begins with a heartbeat.
func TestARepeatedReadGivesTheSameToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := createdAt(game(5, false, human(2)), created)
		other := createdAt(game(6, true, human(1), ai(), ai(), ai()), created.Add(time.Minute))
		e := newEnv(t, g, other)
		s := e.open(1, "")
		count := len(s.sink.messages())
		token := s.sink.last(t).token

		// The same games, read again, built afresh.
		e.games.set(createdAt(game(5, false, human(2)), created), createdAt(game(6, true, human(1), ai(), ai(), ai()), created.Add(time.Minute)))
		e.notifier.announce()
		wait(gap)
		requireReads(t, e.games, 2)
		if sent := s.sink.messages(); len(sent) != count {
			t.Errorf("a read that found the same games sent %+v", sent[count:])
		}

		again := e.open(1, token)
		if got := again.sink.last(t); got.kind != "heartbeat" || got.token != token {
			t.Errorf("a stream opened with the token of the unchanged lists was sent %+v, want a heartbeat with it", got)
		}
	})
}

// A move in a game changes no lobby token. A move changes the game's state
// and nothing a lobby entry holds, so a read after it gives the entry as
// before, with the creation time it had.
func TestAMoveInAGameChangesNoToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := createdAt(game(5, true, human(1), human(2), ai(), ai()), created)
		e := newEnv(t, started, createdAt(game(6, false, human(2)), created.Add(time.Hour)))
		s := e.open(1, "")
		token := s.sink.last(t).token
		count := len(s.sink.messages())

		// A move is announced to the lobby as a possible change; the read it
		// causes finds each entry as it was.
		for range 3 {
			e.games.set(
				createdAt(game(5, true, human(1), human(2), ai(), ai()), created),
				createdAt(game(6, false, human(2)), created.Add(time.Hour)),
			)
			e.notifier.announce()
			wait(gap)
		}
		if sent := s.sink.messages(); len(sent) != count {
			t.Errorf("a move sent %+v", sent[count:])
		}
		if got := e.open(1, token).sink.last(t); got.kind != "heartbeat" || got.token != token {
			t.Errorf("after the moves a stream opened with the earlier token was sent %+v, want a heartbeat with it", got)
		}
	})
}
