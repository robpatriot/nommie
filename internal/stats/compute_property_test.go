package stats_test

import (
	"cmp"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/stats"
	"github.com/robpatriot/nommie/internal/storage"
)

func drawOccupant(t *rapid.T) engine.Occupant {
	person := rapid.SampledFrom([]engine.PlayerID{ann, ben, cat, don}).Draw(t, "person")
	a := added(rapid.SampledFrom(append(ai.Personalities(), "retired")).Draw(t, "personality"))
	if rapid.IntRange(0, 3).Draw(t, "old") == 0 {
		a.Version.Minor++
	}
	switch rapid.IntRange(0, 2).Draw(t, "kind") {
	case 0:
		return human(person)
	case 1:
		a.Original = engine.Human{Player: person, Joined: 1}
		return a
	}
	return a
}

// drawGame draws a finished game scored as the rules say. A person may hold
// only one seat of it.
func drawGame(t *rapid.T, id int) storage.PlayedGame {
	var seats [engine.Seats]engine.Occupant
	used := map[engine.PlayerID]bool{}
	for i := range seats {
		o := drawOccupant(t)
		if p := personIn(o); p != 0 {
			if used[p] {
				o = added(ai.Reckoner)
			}
			used[p] = true
		}
		seats[i] = o
	}
	g := newGame(id, day(rapid.IntRange(1, 3).Draw(t, "ended")), seats)
	// How often each seat's rounds are a stand-in's, in tenths: around a half
	// puts a game near the boundary of a person's game.
	var away [engine.Seats]int
	for i := range away {
		away[i] = rapid.SampledFrom([]int{0, 1, 5, 9}).Draw(t, "away")
	}
	for i := range g.Rounds {
		r := &g.Rounds[i]
		r.Trump = rapid.SampledFrom([]engine.Trump{
			engine.TrumpClubs, engine.TrumpDiamonds, engine.TrumpHearts, engine.TrumpSpades, engine.NoTrumps,
		}).Draw(t, "trump")
		r.TrumpSeat = engine.Seat(rapid.IntRange(0, 3).Draw(t, "chooser"))
		left := handSizes[i]
		for s := range engine.Seats {
			n := left
			if s < engine.Seats-1 {
				n = rapid.IntRange(0, left).Draw(t, "tricks")
			}
			left -= n
			r.Tricks[s] = n
			bid := n
			if !rapid.Bool().Draw(t, "made") {
				bid = (n + 1) % (handSizes[i] + 1)
			}
			r.Bids[s] = bid
			r.Scores[s] = n
			if bid == n {
				r.Scores[s] += 10
			}
			r.StoodIn[s] = rapid.IntRange(0, 9).Draw(t, "stand-in") < away[s]
		}
	}
	return g
}

func personIn(o engine.Occupant) engine.PlayerID {
	switch v := o.(type) {
	case engine.Human:
		return v.Player
	case engine.AI:
		return v.Original.Player
	}
	return 0
}

// expected is the figures as the acceptance criteria word them, keyed so that
// they can be set beside what Compute gives.
type expected struct {
	games, rounds, tricks int
	compared              map[string]stats.Compared
	winning               stats.Mean
	halfway               stats.Tally
	records               map[string]stats.Record
	ais                   map[string]*stats.AI
}

func count(t *stats.Tally, yes bool) {
	t.Of++
	if yes {
		t.Count++
	}
}

func (e *expected) add(key string, viewer, yes bool) {
	c := e.compared[key]
	if viewer {
		count(&c.Viewer, yes)
	} else {
		count(&c.Others, yes)
	}
	e.compared[key] = c
}

// offer gives the record to a result that beats it. Results are offered in
// the order that breaks ties.
func (e *expected) offer(key string, g storage.PlayedGame, p engine.PlayerID, value int) {
	if held, ok := e.records[key]; !ok || value > held.Value {
		e.records[key] = stats.Record{Holder: p, Name: g.Names[p], Value: value, Ended: g.Ended}
	}
}

func expect(games []storage.PlayedGame, viewer engine.PlayerID) expected {
	e := expected{
		compared: map[string]stats.Compared{},
		records:  map[string]stats.Record{},
		ais:      map[string]*stats.AI{},
	}
	for _, p := range ai.Personalities() {
		e.ais[p] = &stats.AI{}
	}
	games = slices.Clone(games)
	slices.SortFunc(games, func(a, b storage.PlayedGame) int {
		return cmp.Or(a.Ended.Compare(b.Ended), cmp.Compare(a.ID, b.ID))
	})
	for _, g := range games {
		var totals, atHalf [engine.Seats]int
		var behind [engine.Seats]int
		e.games++
		for i, r := range g.Rounds {
			e.rounds++
			for s := range engine.Seats {
				e.tricks += r.Tricks[s]
				totals[s] += r.Scores[s]
			}
			best := slices.Max(totals[:])
			for s := range engine.Seats {
				behind[s] = max(behind[s], best-totals[s])
			}
			if i == 12 {
				atHalf = totals
			}
		}
		top := slices.Max(totals[:])
		winners := 0
		for _, v := range totals {
			if v == top {
				winners++
			}
		}
		e.winning.Total += top
		e.winning.Count++
		leaders, leader := 0, 0
		for s, v := range atHalf {
			if v == slices.Max(atHalf[:]) {
				leaders, leader = leaders+1, s
			}
		}
		if leaders == 1 {
			count(&e.halfway, totals[leader] == top)
		}

		var theirs []int // the seats whose person's game this is
		for s, o := range g.Seats {
			p := personIn(o)
			if p == 0 {
				continue
			}
			own, run := 0, 0
			for i, r := range g.Rounds {
				if r.StoodIn[s] {
					run = 0
					continue
				}
				own++
				made := r.Tricks[s] == r.Bids[s]
				mine := p == viewer
				e.add("all", mine, made)
				e.add(key("bid", r.Bids[s]), mine, made)
				e.add(key("size", handSizes[i]), mine, made)
				if int(r.Dealer) == s {
					e.add("dealer", mine, made)
				} else {
					e.add("not dealer", mine, made)
				}
				if int(r.TrumpSeat) == s {
					for _, trump := range []engine.Trump{
						engine.TrumpClubs, engine.TrumpDiamonds, engine.TrumpHearts, engine.TrumpSpades, engine.NoTrumps,
					} {
						e.add(key("chosen", int(trump)), mine, r.Trump == trump)
					}
					e.add(key("after", int(r.Trump)), mine, made)
				}
				if made {
					run++
					e.offer("run", g, p, run)
					e.offer("bid", g, p, r.Bids[s])
				} else {
					run = 0
				}
			}
			if own < 14 {
				continue
			}
			theirs = append(theirs, s)
			e.offer("score", g, p, totals[s])
			if totals[s] != top {
				continue
			}
			if winners == 1 {
				sorted := slices.Sorted(slices.Values(totals[:]))
				e.offer("win", g, p, top-sorted[len(sorted)-2])
			}
			if behind[s] > 0 {
				e.offer("comeback", g, p, behind[s])
			}
		}

		for s, o := range g.Seats {
			a, ok := o.(engine.AI)
			if !ok || personIn(o) != 0 || e.ais[a.Personality] == nil {
				continue
			}
			for label, other := range e.ais {
				count(&other.Picked, label == a.Personality)
			}
			got := e.ais[a.Personality]
			if current, _ := ai.Version(a.Personality); a.Version != current {
				continue
			}
			got.Score.Total += totals[s]
			got.Score.Count++
			count(&got.Won, totals[s] == top)
			for _, r := range g.Rounds {
				count(&got.Made, r.Tricks[s] == r.Bids[s])
			}
			for _, person := range theirs {
				c := &got.Beaten.Others
				if personIn(g.Seats[person]) == viewer {
					c = &got.Beaten.Viewer
				}
				count(c, totals[person] > totals[s])
			}
		}
	}
	return e
}

func key(kind string, n int) string { return kind + " " + string(rune('A'+n)) }

// Every figure and record agrees with the acceptance criteria worked out
// independently, over drawn games given in any order.
func TestFiguresAgreeWithTheCriteria(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 4).Draw(t, "games")
		games := make([]storage.PlayedGame, n)
		for i := range games {
			games[i] = drawGame(t, i+1)
		}
		games = rapid.Permutation(games).Draw(t, "order")
		viewer := rapid.SampledFrom([]engine.PlayerID{ann, ben, 99}).Draw(t, "viewer")

		got := stats.Compute(games, viewer)
		want := expect(games, viewer)

		if got.Games != want.games || got.Rounds != want.rounds || got.Tricks != want.tricks {
			t.Fatalf("totals %d, %d, %d; want %d, %d, %d", got.Games, got.Rounds, got.Tricks, want.games, want.rounds, want.tricks)
		}
		same := func(what string, figure stats.Compared, k string) {
			if figure != want.compared[k] {
				t.Fatalf("%s: %+v, want %+v", what, figure, want.compared[k])
			}
		}
		same("all bids", got.Made, "all")
		same("dealer", got.Dealer, "dealer")
		same("not dealer", got.NotDealer, "not dealer")
		for bid := range 14 {
			same(key("bid", bid), got.ByBid[bid], key("bid", bid))
		}
		for cards := 2; cards <= 13; cards++ {
			same(key("size", cards), handSize(got, cards), key("size", cards))
		}
		// Each share is out of all of that part's choices, which a trump
		// nobody chose is out of too.
		if len(got.Trumps) != 5 {
			t.Fatalf("%d trumps, want 5", len(got.Trumps))
		}
		for _, trump := range got.Trumps {
			same(key("chosen", int(trump.Trump)), trump.Chosen, key("chosen", int(trump.Trump)))
			same(key("after", int(trump.Trump)), trump.Made, key("after", int(trump.Trump)))
		}
		if got.WinningScore != want.winning || got.HalfwayLeader != want.halfway {
			t.Fatalf("winning %v halfway %v; want %v and %v", got.WinningScore, got.HalfwayLeader, want.winning, want.halfway)
		}
		for k, record := range map[string]*stats.Record{
			"score": got.HighestScore, "run": got.LongestRun, "bid": got.HighestBid,
			"win": got.BiggestWin, "comeback": got.BiggestComeback,
		} {
			held, ok := want.records[k]
			if (record != nil) != ok || ok && !reflect.DeepEqual(*record, held) {
				t.Fatalf("record %s: %+v, want %+v (held %t)", k, record, held, ok)
			}
		}
		if len(got.AIs) != len(want.ais) {
			t.Fatalf("%d AIs, want %d", len(got.AIs), len(want.ais))
		}
		for i, label := range ai.Personalities() {
			a, w := got.AIs[i], want.ais[label]
			if a.Personality != label || a.Picked != w.Picked || a.Score != w.Score || a.Won != w.Won ||
				a.Made != w.Made || a.Beaten != w.Beaten {
				t.Fatalf("AI %s: %+v, want %+v", label, a, *w)
			}
		}
	})
}
