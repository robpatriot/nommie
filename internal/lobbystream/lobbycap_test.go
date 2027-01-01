package lobbystream_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/lobbystream"
	"github.com/robpatriot/nommie/internal/storage"
)

// The cap on the games to join and to watch, and the totals that go with the
// lists (docs/live-updates.md, "The lobby stream"). The cap of 200 is written
// out, not taken from the package.

const capMe = engine.PlayerID(1)

// ---- a sink that records totals ----

type capTotals struct {
	join, watch, free int
}

type capMessage struct {
	kind              string // "lists" or "heartbeat"
	mine, join, watch []storage.GameID
	totals            capTotals
	token             string
}

type capSink struct {
	mu   sync.Mutex
	sent []capMessage
}

func capIDs(entries []lobbystream.Entry) []storage.GameID {
	out := []storage.GameID{}
	for _, e := range entries {
		out = append(out, e.Game.ID)
	}
	return out
}

func (s *capSink) Lists(l lobbystream.Lists, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, capMessage{
		kind: "lists", mine: capIDs(l.Mine), join: capIDs(l.ToJoin), watch: capIDs(l.ToWatch),
		totals: capTotals{join: l.ToJoinTotal, watch: l.ToWatchTotal, free: l.FreeSeatsTotal},
		token:  token,
	})
	return nil
}

func (s *capSink) Heartbeat(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, capMessage{kind: "heartbeat", token: token})
	return nil
}

func (s *capSink) messages() []capMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

func (s *capSink) last(t *testing.T) capMessage {
	t.Helper()
	sent := s.messages()
	if len(sent) == 0 {
		t.Fatal("the stream sent nothing")
	}
	return sent[len(sent)-1]
}

// capOpen runs a stream until the test ends.
func capOpen(t *testing.T, e *env, player engine.PlayerID, lastToken string) *capSink {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	sink := &capSink{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = e.hub.Stream(ctx, player, lastToken, sink)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	synctest.Wait()
	return sink
}

// ---- games ----

type capKind int

const (
	capFree3  capKind = iota // to join: one human, three free seats
	capFree1                 // to join: three humans, one free seat
	capAIOnly                // to join: three humans and an AI player, none free
	capAIFree                // to join: a human, an AI player, two free seats
	capFull                  // unstarted, full of humans: in no list
	capWatch                 // in progress
	capSeated                // mine: unstarted, three free seats
)

func capGame(id storage.GameID, kind capKind) storage.ListedGame {
	switch kind {
	case capFree3:
		return game(id, false, human(2))
	case capFree1:
		return game(id, false, human(2), human(3), human(4))
	case capAIOnly:
		return game(id, false, human(2), human(3), human(4), ai())
	case capAIFree:
		return game(id, false, human(2), ai())
	case capFull:
		return game(id, false, human(2), human(3), human(4), human(5))
	case capWatch:
		return game(id, true, human(2), ai(), ai(), ai())
	case capSeated:
		return game(id, false, human(capMe))
	}
	panic("no such kind of game")
}

// capRun returns n games of one kind, newest first, the newest with the id
// newest and each older one with the id below.
func capRun(newest storage.GameID, n int, kind capKind) []storage.ListedGame {
	out := make([]storage.ListedGame, n)
	for i := range out {
		out[i] = capGame(newest-storage.GameID(i), kind)
	}
	return out
}

func capRange(newest storage.GameID, n int) []storage.GameID {
	out := []storage.GameID{}
	for i := range n {
		out = append(out, newest-storage.GameID(i))
	}
	return out
}

func capRequireIDs(t *testing.T, list string, got, want []storage.GameID) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s holds %d games %v, want %d %v", list, len(got), got, len(want), want)
	}
}

// ---- the totals ----

// The games to join and to watch are each the newest 200, and the person's own
// are sent however old. The totals count every game, the ones left out
// included. The free seats are those nobody holds in the games to join: an AI
// player's seat is not free, and the person's own games and a full unstarted
// game of others count in no total.
func TestTheTotalsCountEveryGameAndOnlyFreeSeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		games := slices.Concat(
			capRun(1000, 200, capAIOnly), // 200 to join, no free seat
			capRun(700, 5, capFree3),     // left out: 15 free seats
			capRun(600, 4, capFree1),     // left out: 4
			capRun(500, 3, capAIFree),    // left out: 6
			capRun(400, 7, capFull),
			capRun(300, 201, capWatch), // one left out
			capRun(50, 1, capSeated),   // mine, older than every other
		)
		e := newEnv(t, games...)
		got := capOpen(t, e, capMe, "").last(t)
		capRequireIDs(t, "to join", got.join, capRange(1000, 200))
		capRequireIDs(t, "to watch", got.watch, capRange(300, 200))
		capRequireIDs(t, "my games", got.mine, []storage.GameID{50})
		if want := (capTotals{join: 212, watch: 201, free: 25}); got.totals != want {
			t.Errorf("the totals are %+v, want %+v", got.totals, want)
		}
	})
}

// ---- the token ----

// capFullLists is both lists full, with one older game left out of each: the
// last of the games to join, and the last of all, a game to watch.
func capFullLists() []storage.ListedGame {
	return slices.Concat(
		capRun(3000, 200, capWatch),
		capRun(2000, 200, capFree3),
		capRun(20, 1, capFree3),
		capRun(10, 1, capWatch),
	)
}

// A free seat taken in a game to join that the lists leave out changes the
// total of free seats alone, and sends the lists again with another token,
// though the games shown are the same. A stream opened with the earlier token
// is then sent lists, and with the new one a heartbeat.
func TestALeftOutGameThatMovesATotalSendsTheListsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, capFullLists()...)
		s := capOpen(t, e, capMe, "")
		first := s.last(t)
		if before := (capTotals{join: 201, watch: 201, free: 603}); first.totals != before {
			t.Fatalf("the totals are %+v, want %+v", first.totals, before)
		}

		games := capFullLists()
		i := slices.IndexFunc(games, func(g storage.ListedGame) bool { return g.ID == 20 })
		games[i] = game(20, false, human(2), human(3))
		e.games.set(games...)
		e.notifier.announce()
		wait(gap)

		sent := s.messages()
		if len(sent) != 2 || sent[1].kind != "lists" {
			t.Fatalf("the stream sent %d messages, want the lists twice", len(sent))
		}
		got := sent[1]
		capRequireIDs(t, "to join", got.join, capRange(2000, 200))
		capRequireIDs(t, "to watch", got.watch, capRange(3000, 200))
		want := capTotals{join: 201, watch: 201, free: 602}
		if got.totals != want {
			t.Errorf("the totals are %+v, want %+v", got.totals, want)
		}
		if got.token == first.token {
			t.Error("the token is the same after a total moved")
		}

		if m := capOpen(t, e, capMe, first.token).last(t); m.kind != "lists" || m.token != got.token || m.totals != want {
			t.Errorf("a stream opened with the earlier token was sent a %s with totals %+v, want the lists", m.kind, m.totals)
		}
		current := capOpen(t, e, capMe, got.token).messages()
		if len(current) != 1 || current[0].kind != "heartbeat" || current[0].token != got.token {
			t.Errorf("a stream opened with the current token was sent %d messages, want one heartbeat with it", len(current))
		}
	})
}
