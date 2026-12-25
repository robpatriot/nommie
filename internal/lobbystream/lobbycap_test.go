package lobbystream_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"pgregory.net/rapid"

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
	capFree3   capKind = iota // to join: one human, three free seats
	capFree1                  // to join: three humans, one free seat
	capAIOnly                 // to join: three humans and an AI player, none free
	capAIFree                 // to join: a human, an AI player, two free seats
	capFull                   // unstarted, full of humans: in no list
	capWatch                  // in progress
	capSeated                 // mine: unstarted, three free seats
	capPlaying                // mine: in progress
	capAway                   // mine: left, may take back
	capKinds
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
	case capPlaying:
		return game(id, true, human(capMe), ai(), ai(), ai())
	case capAway:
		return game(id, true, standIn(capMe), human(2), ai(), ai())
	case capKinds: // not a kind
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

// ---- the cap ----

// Exactly 200 games are all sent; with 201 the oldest is left out, and still
// counted.
func TestEachListHoldsTheNewestTwoHundred(t *testing.T) {
	for _, c := range []struct {
		name string
		kind capKind
		n    int
		sent int
	}{
		{"200 to join", capFree3, 200, 200},
		{"201 to join", capFree3, 201, 200},
		{"200 to watch", capWatch, 200, 200},
		{"201 to watch", capWatch, 201, 200},
		{"450 to join", capFree3, 450, 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, capRun(1000, c.n, c.kind)...)
				got := capOpen(t, e, capMe, "").last(t)
				join, watch := []storage.GameID{}, []storage.GameID{}
				totals := capTotals{}
				if c.kind == capWatch {
					watch = capRange(1000, c.sent)
					totals.watch = c.n
				} else {
					join = capRange(1000, c.sent)
					totals.join, totals.free = c.n, 3*c.n
				}
				capRequireIDs(t, "to join", got.join, join)
				capRequireIDs(t, "to watch", got.watch, watch)
				if got.totals != totals {
					t.Errorf("the totals are %+v, want %+v", got.totals, totals)
				}
			})
		})
	}
}

// The two lists are capped separately: neither uses up the other's 200.
func TestTheTwoListsAreCappedSeparately(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var games []storage.ListedGame
		var join, watch []storage.GameID
		// Newest first, the two kinds taking turns: 210 of each.
		for i := range 420 {
			id := storage.GameID(1000 - i)
			if i%2 == 0 {
				games = append(games, capGame(id, capFree1))
				if len(join) < 200 {
					join = append(join, id)
				}
			} else {
				games = append(games, capGame(id, capWatch))
				if len(watch) < 200 {
					watch = append(watch, id)
				}
			}
		}
		e := newEnv(t, games...)
		got := capOpen(t, e, capMe, "").last(t)
		capRequireIDs(t, "to join", got.join, join)
		capRequireIDs(t, "to watch", got.watch, watch)
		if want := (capTotals{join: 210, watch: 210, free: 210}); got.totals != want {
			t.Errorf("the totals are %+v, want %+v", got.totals, want)
		}
	})
}

// The person's own games are neither cut, however old, nor counted against a
// list's 200 or in any total.
func TestTheCapLeavesThePersonsOwnGamesAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		games := slices.Concat(
			capRun(2000, 1, capSeated), capRun(1999, 1, capPlaying), capRun(1998, 1, capAway),
			capRun(1500, 200, capFree3),
			capRun(1000, 200, capWatch),
			capRun(3, 1, capSeated), capRun(2, 1, capPlaying), capRun(1, 1, capAway),
		)
		e := newEnv(t, games...)
		got := capOpen(t, e, capMe, "").last(t)
		capRequireIDs(t, "my games", got.mine, []storage.GameID{2000, 1999, 1998, 3, 2, 1})
		capRequireIDs(t, "to join", got.join, capRange(1500, 200))
		capRequireIDs(t, "to watch", got.watch, capRange(1000, 200))
		if want := (capTotals{join: 200, watch: 200, free: 600}); got.totals != want {
			t.Errorf("the totals are %+v, want %+v", got.totals, want)
		}
	})
}

func TestMoreThanTwoHundredOfThePersonsOwnGamesAreAllSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, capRun(1000, 201, capPlaying)...)
		got := capOpen(t, e, capMe, "").last(t)
		capRequireIDs(t, "my games", got.mine, capRange(1000, 201))
		if got.totals != (capTotals{}) {
			t.Errorf("the totals are %+v, want none", got.totals)
		}
	})
}

// ---- the totals ----

// The free seats are those nobody holds in every game to join, the ones left
// out included. An AI player's seat is not free, and the person's own games
// and a full unstarted game of others count in no total.
func TestTheTotalsCountEveryGameAndOnlyFreeSeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		games := slices.Concat(
			capRun(1000, 200, capAIOnly), // 200 to join, no free seat
			capRun(700, 5, capFree3),     // left out: 15 free seats
			capRun(600, 4, capFree1),     // left out: 4
			capRun(500, 3, capAIFree),    // left out: 6
			capRun(400, 7, capFull),
			capRun(300, 2, capWatch),
			capRun(200, 1, capSeated),
		)
		e := newEnv(t, games...)
		got := capOpen(t, e, capMe, "").last(t)
		capRequireIDs(t, "to join", got.join, capRange(1000, 200))
		capRequireIDs(t, "to watch", got.watch, []storage.GameID{300, 299})
		capRequireIDs(t, "my games", got.mine, []storage.GameID{200})
		if want := (capTotals{join: 212, watch: 2, free: 25}); got.totals != want {
			t.Errorf("the totals are %+v, want %+v", got.totals, want)
		}
	})
}

// The totals are for the person: a game one is seated in counts for the other,
// who could join it.
func TestTheTotalsAreForThePerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t,
			game(3, false, human(2)),                  // 2's own, three free
			game(2, false, human(4), human(5)),        // two free
			game(1, true, human(3), ai(), ai(), ai()), // 3's own
		)
		for player, want := range map[engine.PlayerID]capTotals{
			capMe: {join: 2, watch: 1, free: 5},
			2:     {join: 1, watch: 1, free: 2},
			3:     {join: 2, watch: 0, free: 5},
		} {
			if got := capOpen(t, e, player, "").last(t); got.totals != want {
				t.Errorf("player %d was sent the totals %+v, want %+v", player, got.totals, want)
			}
		}
	})
}

// For any games, each list holds the newest 200 of its kind, the person's own
// are all sent, and the totals count every game.
func TestTheCapAndTotalsHoldForAnyGames(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		type block struct {
			kind capKind
			n    int
		}
		blocks := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) block {
			return block{
				kind: capKind(rapid.IntRange(0, int(capKinds)-1).Draw(rt, "kind")),
				n:    rapid.IntRange(0, 150).Draw(rt, "n"),
			}
		}), 0, 8).Draw(rt, "blocks")

		var games []storage.ListedGame
		mine, join, watch := []storage.GameID{}, []storage.GameID{}, []storage.GameID{}
		want := capTotals{}
		id := storage.GameID(10000)
		for _, b := range blocks {
			for range b.n {
				games = append(games, capGame(id, b.kind))
				free := map[capKind]int{capFree3: 3, capFree1: 1, capAIFree: 2}[b.kind]
				switch b.kind {
				case capFree3, capFree1, capAIOnly, capAIFree:
					want.join++
					want.free += free
					if len(join) < 200 {
						join = append(join, id)
					}
				case capWatch:
					want.watch++
					if len(watch) < 200 {
						watch = append(watch, id)
					}
				case capSeated, capPlaying, capAway:
					mine = append(mine, id)
				case capFull, capKinds: // in no list and no total
				}
				id--
			}
		}

		// rapid cannot run inside a bubble, so each case has its own.
		var sent []capMessage
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, games...)
			sent = capOpen(t, e, capMe, "").messages()
		})
		if len(sent) != 1 || sent[0].kind != "lists" {
			rt.Fatalf("the stream sent %d messages, want the lists", len(sent))
		}
		got := sent[0]
		if !slices.Equal(got.mine, mine) {
			rt.Fatalf("my games are %v, want %v", got.mine, mine)
		}
		if !slices.Equal(got.join, join) {
			rt.Fatalf("to join are %v, want %v", got.join, join)
		}
		if !slices.Equal(got.watch, watch) {
			rt.Fatalf("to watch are %v, want %v", got.watch, watch)
		}
		if got.totals != want {
			rt.Fatalf("the totals are %+v, want %+v", got.totals, want)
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

// capWith returns the games with the one of id replaced, or removed if there
// is no replacement.
func capWith(games []storage.ListedGame, id storage.GameID, replacement ...storage.ListedGame) []storage.ListedGame {
	i := slices.IndexFunc(games, func(g storage.ListedGame) bool { return g.ID == id })
	return slices.Replace(slices.Clone(games), i, i+1, replacement...)
}

// A change to a left-out game that moves a total sends the lists again, with
// another token, though the games shown are the same. A stream opened with the
// earlier token is then sent lists, and with the new one a heartbeat.
func TestALeftOutGameThatMovesATotalSendsTheListsAgain(t *testing.T) {
	full := capTotals{join: 201, watch: 201, free: 603}
	// Joined only by taking an AI player's seat, and older than every other.
	noFreeSeat := game(5, false, human(2), ai(), ai(), ai())
	for _, c := range []struct {
		name  string
		games []storage.ListedGame
		want  capTotals
		// older are left-out games there before the change, beyond the full
		// lists.
		older []storage.ListedGame
	}{
		{"a game to join deleted", capWith(capFullLists(), 20), capTotals{join: 200, watch: 201, free: 600}, nil},
		{"a game to watch deleted", capWith(capFullLists(), 10), capTotals{join: 201, watch: 200, free: 603}, nil},
		{"a game started", capWith(capFullLists(), 20, capGame(20, capWatch)), capTotals{join: 200, watch: 202, free: 600}, nil},
		{"a free seat taken", capWith(capFullLists(), 20, game(20, false, human(2), human(3))), capTotals{join: 201, watch: 201, free: 602}, nil},
		{"a free seat given to an AI player", capWith(capFullLists(), 20, game(20, false, human(2), ai())), capTotals{join: 201, watch: 201, free: 602}, nil},
		{"a game to join with no free seat deleted", capFullLists(), full, []storage.ListedGame{noFreeSeat}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, slices.Concat(capFullLists(), c.older)...)
				s := capOpen(t, e, capMe, "")
				first := s.last(t)
				before := full
				before.join += len(c.older)
				if first.totals != before {
					t.Fatalf("the totals are %+v, want %+v", first.totals, before)
				}

				e.games.set(c.games...)
				e.notifier.announce()
				wait(gap)

				sent := s.messages()
				if len(sent) != 2 || sent[1].kind != "lists" {
					t.Fatalf("the stream sent %d messages, want the lists twice", len(sent))
				}
				got := sent[1]
				capRequireIDs(t, "to join", got.join, capRange(2000, 200))
				capRequireIDs(t, "to watch", got.watch, capRange(3000, 200))
				if got.totals != c.want {
					t.Errorf("the totals are %+v, want %+v", got.totals, c.want)
				}
				if got.token == first.token {
					t.Error("the token is the same after a total moved")
				}

				if m := capOpen(t, e, capMe, first.token).last(t); m.kind != "lists" || m.token != got.token || m.totals != c.want {
					t.Errorf("a stream opened with the earlier token was sent a %s with totals %+v, want the lists", m.kind, m.totals)
				}
				current := capOpen(t, e, capMe, got.token).messages()
				if len(current) != 1 || current[0].kind != "heartbeat" || current[0].token != got.token {
					t.Errorf("a stream opened with the current token was sent %d messages, want one heartbeat with it", len(current))
				}
			})
		})
	}
}

// A change to a left-out game that alters neither what is shown nor a total
// sends nothing, and leaves the token naming the lists.
func TestALeftOutGameThatMovesNoTotalSendsNothing(t *testing.T) {
	renamed := func(id storage.GameID, kind capKind) storage.ListedGame {
		g := capGame(id, kind)
		g.Name = "another name"
		return g
	}
	for _, c := range []struct {
		name  string
		games []storage.ListedGame
	}{
		{"a game to join renamed", capWith(capFullLists(), 20, renamed(20, capFree3))},
		{"a game to watch renamed", capWith(capFullLists(), 10, renamed(10, capWatch))},
		{"another person in a seat", capWith(capFullLists(), 20, game(20, false, human(9)))},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, capFullLists()...)
				s := capOpen(t, e, capMe, "")
				token := s.last(t).token

				e.games.set(c.games...)
				e.notifier.announce()
				wait(gap)

				requireReads(t, e.games, 2)
				if n := len(s.messages()); n != 1 {
					t.Errorf("the stream sent %d messages, want only the first lists", n)
				}
				again := capOpen(t, e, capMe, token).messages()
				if len(again) != 1 || again[0].kind != "heartbeat" || again[0].token != token {
					t.Errorf("a stream opened with the token was sent %d messages, want one heartbeat with it", len(again))
				}
			})
		})
	}
}
