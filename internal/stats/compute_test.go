package stats_test

import (
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/stats"
	"github.com/robpatriot/nommie/internal/storage"
)

// handSizes is the hand size of each round, from the rules document.
var handSizes = [engine.Rounds]int{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

const (
	ann engine.PlayerID = 11
	ben engine.PlayerID = 12
	cat engine.PlayerID = 13
	don engine.PlayerID = 14
)

var names = map[engine.PlayerID]string{ann: "Ann", ben: "Ben", cat: "Cat", don: "Don"}

func day(n int) time.Time { return time.Date(2024, 1, n, 12, 0, 0, 0, time.UTC) }

func human(p engine.PlayerID) engine.Occupant { return engine.Human{Player: p, Joined: 1} }

// added returns an AI player the host added, of the personality's current
// version.
func added(personality string) engine.AI {
	version, ok := ai.Version(personality)
	if !ok {
		version = engine.AIVersion{Major: 1}
	}
	return engine.AI{Personality: personality, Difficulty: "strong", Version: version, Name: "HAL"}
}

// leftBy returns an AI standing in for the person to the end.
func leftBy(p engine.PlayerID, personality string) engine.AI {
	a := added(personality)
	a.Original = engine.Human{Player: p, Joined: 1}
	return a
}

func people() [engine.Seats]engine.Occupant {
	return [engine.Seats]engine.Occupant{human(ann), human(ben), human(cat), human(don)}
}

// newGame is a game in which nobody makes a bid and nobody scores: every seat
// bids 1, seat 0 takes every trick. Seat 0 chooses clubs each round and the
// deal passes round from seat 0.
func newGame(id int, ended time.Time, seats [engine.Seats]engine.Occupant) storage.PlayedGame {
	g := storage.PlayedGame{ID: storage.GameID(id), Ended: ended, Seats: seats, Names: names}
	for i := range engine.Rounds {
		r := storage.PlayedRound{TrumpSeat: 0}
		r.Dealer = engine.Seat(i % engine.Seats)
		r.Trump = engine.TrumpClubs
		r.Bids = [engine.Seats]int{1, 1, 1, 1}
		r.Tricks = [engine.Seats]int{handSizes[i], 0, 0, 0}
		g.Rounds = append(g.Rounds, r)
	}
	return g
}

// makes has the seat make its bid in the round (from 0): it takes no trick
// and bid none.
func makes(g storage.PlayedGame, round int, seat engine.Seat) {
	g.Rounds[round].Bids[seat] = g.Rounds[round].Tricks[seat]
}

// makesBid has a seat other than 0 make a bid of n in the round, seat 0
// taking the rest of the tricks and missing.
func makesBid(g storage.PlayedGame, round int, seat engine.Seat, n int) {
	r := &g.Rounds[round]
	r.Tricks[seat] = n
	r.Tricks[0] = handSizes[round] - n
	r.Bids[seat] = n
	r.Bids[0] = r.Tricks[0] + 1
}

// points gives each seat its points in the round (from 0).
func points(g storage.PlayedGame, round int, scores ...int) {
	copy(g.Rounds[round].Scores[:], scores)
}

func standIn(g storage.PlayedGame, seat engine.Seat, rounds ...int) {
	for _, r := range rounds {
		g.Rounds[r].StoodIn[seat] = true
	}
}

func firstRounds(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func compute(viewer engine.PlayerID, games ...storage.PlayedGame) stats.Stats {
	return stats.Compute(games, viewer)
}

func tally(count, of int) stats.Tally { return stats.Tally{Count: count, Of: of} }

func wantCompared(t *testing.T, what string, got stats.Compared, others, viewer stats.Tally) {
	t.Helper()
	if got.Others != others || got.Viewer != viewer {
		t.Errorf("%s: others %v and viewer %v, want %v and %v", what, got.Others, got.Viewer, others, viewer)
	}
}

func handSize(s stats.Stats, cards int) stats.Compared {
	for _, h := range s.ByHandSize {
		if h.Cards == cards {
			return h.Made
		}
	}
	return stats.Compared{}
}

func trumpOf(t *testing.T, s stats.Stats, trump engine.Trump) stats.Trump {
	t.Helper()
	for _, v := range s.Trumps {
		if v.Trump == trump {
			return v
		}
	}
	t.Fatalf("no figure for trump %v in %v", trump, s.Trumps)
	return stats.Trump{}
}

func aiOf(t *testing.T, s stats.Stats, personality string) stats.AI {
	t.Helper()
	for _, a := range s.AIs {
		if a.Personality == personality {
			return a
		}
	}
	t.Fatalf("personality %q is not listed", personality)
	return stats.AI{}
}

func wantRecord(t *testing.T, what string, got *stats.Record, holder engine.PlayerID, value int, ended time.Time) {
	t.Helper()
	if got == nil {
		t.Errorf("%s: nobody holds it, want %s with %d", what, names[holder], value)
		return
	}
	if got.Holder != holder || got.Name != names[holder] || got.Value != value || !got.Ended.Equal(ended) {
		t.Errorf("%s: %+v, want holder %d %q, value %d, ended %v", what, *got, holder, names[holder], value, ended)
	}
}

func wantNoRecord(t *testing.T, what string, got *stats.Record) {
	t.Helper()
	if got != nil {
		t.Errorf("%s: %+v, want nobody", what, *got)
	}
}

func TestNoGames(t *testing.T) {
	s := compute(ann)
	if s.Games != 0 || s.Rounds != 0 || s.Tricks != 0 || s.WinningScore.Count != 0 || s.HalfwayLeader.Of != 0 {
		t.Errorf("figures of no games: %+v", s)
	}
	wantCompared(t, "bids made", s.Made, tally(0, 0), tally(0, 0))
	for what, r := range map[string]*stats.Record{
		"highest score": s.HighestScore, "longest run": s.LongestRun, "highest bid": s.HighestBid,
		"biggest win": s.BiggestWin, "biggest comeback": s.BiggestComeback,
	} {
		wantNoRecord(t, what, r)
	}
}

// 1 game is 26 rounds and 184 tricks, all seats included.
func TestTotalsCountEverySeat(t *testing.T) {
	g := newGame(1, day(1), [engine.Seats]engine.Occupant{
		added(ai.Reckoner), added(ai.Random), leftBy(ann, ai.Reckoner), human(ben),
	})
	standIn(g, 2, firstRounds(engine.Rounds)...)
	s := compute(ann, g)
	if s.Games != 1 || s.Rounds != 26 || s.Tricks != 184 {
		t.Errorf("one game gives %d games, %d rounds, %d tricks, want 1, 26, 184", s.Games, s.Rounds, s.Tricks)
	}
	s = compute(ann, g, newGame(2, day(2), people()))
	if s.Games != 2 || s.Rounds != 52 || s.Tricks != 368 {
		t.Errorf("two games give %d games, %d rounds, %d tricks, want 2, 52, 368", s.Games, s.Rounds, s.Tricks)
	}
}

// Every bid figure counts own rounds alone, the viewer's apart from everyone
// else's. Added AIs' bids and stand-ins' rounds are in none of them.
func TestBidFiguresCountOwnRoundsAlone(t *testing.T) {
	g := newGame(1, day(1), [engine.Seats]engine.Occupant{
		human(ann), human(ben), added(ai.Reckoner), leftBy(cat, ai.Reckoner),
	})
	// Ann makes round 1, which she dealt, with 13 cards and a bid of 0; round
	// 13, with 2 cards. A stand-in made a move of hers in round 26, which she
	// also made.
	g.Rounds[0].Tricks = [engine.Seats]int{0, 13, 0, 0}
	g.Rounds[0].Bids[0] = 0
	makes(g, 12, 0)
	makes(g, 25, 0)
	standIn(g, 0, 25)
	// Ben makes 7 tricks in round 2, which he dealt.
	makesBid(g, 1, 1, 7)
	// The AI makes its bid in every round it can: not counted anywhere.
	for r := range engine.Rounds {
		g.Rounds[r].Bids[2] = g.Rounds[r].Tricks[2]
	}
	// The stand-in left Cat's seat its first 10 rounds as her own.
	makes(g, 2, 3)
	makes(g, 20, 3)
	standIn(g, 3, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25)

	s := compute(ann, g)
	// Ann: 25 own rounds, made 2. Ben: 26, made 1. Cat: 10, made 1.
	wantCompared(t, "all bids", s.Made, tally(2, 36), tally(2, 25))
	var ofOthers, ofViewer int
	for _, c := range s.ByBid {
		ofOthers += c.Others.Of
		ofViewer += c.Viewer.Of
	}
	if ofOthers != 36 || ofViewer != 25 {
		t.Errorf("the bids by bid are out of %d and %d, want 36 and 25", ofOthers, ofViewer)
	}
	if got := s.ByBid[0].Viewer; got != tally(1, 1) {
		t.Errorf("Ann's bids of 0: %v, want 1 of 1", got)
	}
	if got := s.ByBid[7].Others; got != tally(1, 1) {
		t.Errorf("others' bids of 7: %v, want 1 of 1", got)
	}
	// Rounds 1 and 26 have 13 cards: for Ann only round 1 is her own.
	if got := handSize(s, 13).Viewer; got != tally(1, 1) {
		t.Errorf("Ann with 13 cards: %v, want 1 of 1", got)
	}
	// Ben has both 13-card rounds, Cat only round 1.
	if got := handSize(s, 13).Others; got != tally(0, 3) {
		t.Errorf("others with 13 cards: %v, want 0 of 3", got)
	}
	// Round 13 is one of the four rounds of 2 cards: rounds 12 to 15.
	if got := handSize(s, 2).Viewer; got != tally(1, 4) {
		t.Errorf("Ann with 2 cards: %v, want 1 of 4", got)
	}
	// Ann (seat 0) dealt rounds 1, 5, 9, 13, 17, 21, 25, all her own, and made
	// rounds 1 and 13.
	wantCompared(t, "dealer", s.Dealer,
		// Ben dealt 7 rounds (2, 6, ... 26) and made one. Cat (seat 3) dealt
		// rounds 4 and 8 of her first ten.
		tally(1, 9), tally(2, 7))
	wantCompared(t, "other seats", s.NotDealer, tally(1, 27), tally(0, 18))
}

func TestNoRoundIsInBothPartsAndViewersSeeDifferentOthers(t *testing.T) {
	g := newGame(1, day(1), people())
	makes(g, 0, 1)
	for _, c := range []struct {
		viewer          engine.PlayerID
		others, viewers stats.Tally
	}{
		{ann, tally(1, 78), tally(0, 26)},
		{ben, tally(0, 78), tally(1, 26)},
		{99, tally(1, 104), tally(0, 0)},
	} {
		wantCompared(t, "bids made", compute(c.viewer, g).Made, c.others, c.viewers)
	}
}

// The viewer's stand-in seat is still their seat.
func TestAStoodInSeatIsStillThePersonsSeat(t *testing.T) {
	g := newGame(1, day(1), [engine.Seats]engine.Occupant{leftBy(ann, ai.Random), human(ben), human(cat), human(don)})
	standIn(g, 0, 20, 21, 22, 23, 24, 25)
	wantCompared(t, "bids made", compute(ann, g).Made, tally(0, 78), tally(0, 20))
}

// Each choice people made counts, in the viewer's part or everyone else's:
// its share of the choices and how often the chooser made their bid.
func TestTrumpChoices(t *testing.T) {
	g := newGame(1, day(1), [engine.Seats]engine.Occupant{human(ann), human(ben), added(ai.Reckoner), human(cat)})
	choose := func(r int, seat engine.Seat, trump engine.Trump) {
		g.Rounds[r].TrumpSeat = seat
		g.Rounds[r].Trump = trump
	}
	// Ann chooses hearts three times and makes one of them.
	choose(0, 0, engine.TrumpHearts)
	choose(1, 0, engine.TrumpHearts)
	choose(2, 0, engine.TrumpHearts)
	g.Rounds[0].Tricks = [engine.Seats]int{5, 8, 0, 0}
	g.Rounds[0].Bids[0] = 5
	// Ben chooses no trumps, and makes it.
	choose(3, 1, engine.NoTrumps)
	makes(g, 3, 1)
	// The AI chooses spades: no choice of a person.
	choose(4, 2, engine.TrumpSpades)
	makes(g, 4, 2)
	// Ann's choice of diamonds in a round a stand-in moved in: not counted.
	choose(5, 0, engine.TrumpDiamonds)
	standIn(g, 0, 5)

	s := compute(ann, g)
	// Ann chose in 26 - 2 (rounds 4 and 5) rounds, one of them not her own.
	const annChoices, otherChoices = 23, 1
	want := []struct {
		trump                  engine.Trump
		others, viewer         stats.Tally
		othersMade, viewerMade stats.Tally
	}{
		{engine.TrumpClubs, tally(0, otherChoices), tally(20, annChoices), tally(0, 0), tally(0, 20)},
		{engine.TrumpDiamonds, tally(0, otherChoices), tally(0, annChoices), tally(0, 0), tally(0, 0)},
		{engine.TrumpHearts, tally(0, otherChoices), tally(3, annChoices), tally(0, 0), tally(1, 3)},
		{engine.TrumpSpades, tally(0, otherChoices), tally(0, annChoices), tally(0, 0), tally(0, 0)},
		{engine.NoTrumps, tally(1, otherChoices), tally(0, annChoices), tally(1, 1), tally(0, 0)},
	}
	if len(s.Trumps) != len(want) {
		t.Fatalf("%d trump figures, want four suits and no trumps", len(s.Trumps))
	}
	for _, w := range want {
		got := trumpOf(t, s, w.trump)
		wantCompared(t, "share of trump", got.Chosen, w.others, w.viewer)
		wantCompared(t, "bid made after choosing", got.Made, w.othersMade, w.viewerMade)
	}
}

// The mean winning score is over all games, whoever won, a game with joint
// winners once. It has no figure for the viewer.
func TestMeanWinningScore(t *testing.T) {
	ais := [engine.Seats]engine.Occupant{added(ai.Random), added(ai.Random), added(ai.Random), added(ai.Random)}
	a := newGame(1, day(1), people())
	points(a, 0, 100, 40, 30, 20)
	b := newGame(2, day(2), ais)
	points(b, 0, 10, 60, 60, 5)
	s := compute(ann, a, b)
	if want := (stats.Mean{Total: 160, Count: 2}); s.WinningScore != want {
		t.Errorf("winning score %v, want %v", s.WinningScore, want)
	}
}

// The leader after round 13, and no other round, is counted when they were
// alone in the lead, and counts as winning when they win jointly.
func TestHalfwayLeader(t *testing.T) {
	ais := [engine.Seats]engine.Occupant{added(ai.Random), leftBy(ann, ai.Random), human(ben), human(cat)}
	cases := []struct {
		name  string
		build func(storage.PlayedGame)
		want  stats.Tally
	}{
		{"leader wins", func(g storage.PlayedGame) { points(g, 12, 20, 10) }, tally(1, 1)},
		{"leader loses", func(g storage.PlayedGame) {
			points(g, 12, 20, 10)
			points(g, 13, 0, 30)
		}, tally(0, 1)},
		{"leader wins jointly", func(g storage.PlayedGame) {
			points(g, 12, 20, 10)
			points(g, 13, 0, 10)
		}, tally(1, 1)},
		{"two share the lead", func(g storage.PlayedGame) {
			points(g, 12, 20, 20)
			points(g, 13, 5)
		}, tally(0, 0)},
		{"nobody has scored", func(g storage.PlayedGame) { points(g, 13, 5) }, tally(0, 0)},
		{"round 14 does not make the halfway leader", func(g storage.PlayedGame) {
			points(g, 12, 10)
			points(g, 13, 0, 50)
		}, tally(0, 1)},
		{"round 13 counts towards it", func(g storage.PlayedGame) {
			points(g, 11, 10)
			points(g, 12, 0, 30)
		}, tally(1, 1)},
	}
	for _, c := range cases {
		g := newGame(1, day(1), ais)
		c.build(g)
		if got := compute(ann, g).HalfwayLeader; got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A person's game is one with 14 or more own rounds. Only such a game gives
// the highest score, the biggest win, the comeback and a pairing with an AI.
func TestAPersonsGameNeedsFourteenOwnRounds(t *testing.T) {
	for _, own := range []int{13, 14} {
		g := newGame(1, day(1), [engine.Seats]engine.Occupant{
			added(ai.Reckoner), leftBy(ann, ai.Random), added(ai.Reckoner), added(ai.Reckoner),
		})
		points(g, 0, 10)
		points(g, 25, 0, 50)
		standIn(g, 1, firstRounds(engine.Rounds-own)...)
		s := compute(ann, g)
		pairings := aiOf(t, s, ai.Reckoner).Beaten
		if own == 13 {
			wantNoRecord(t, "highest score at 13", s.HighestScore)
			wantNoRecord(t, "biggest win at 13", s.BiggestWin)
			wantNoRecord(t, "comeback at 13", s.BiggestComeback)
			wantCompared(t, "beaten at 13", pairings, tally(0, 0), tally(0, 0))
			continue
		}
		wantRecord(t, "highest score at 14", s.HighestScore, ann, 50, day(1))
		wantRecord(t, "biggest win at 14", s.BiggestWin, ann, 40, day(1))
		wantRecord(t, "comeback at 14", s.BiggestComeback, ann, 10, day(1))
		wantCompared(t, "beaten at 14", pairings, tally(0, 0), tally(3, 3))
	}
}

// The longest run is of consecutive own rounds of one game, each with the bid
// made. It does not need a person's game.
func TestLongestRun(t *testing.T) {
	g := newGame(1, day(1), people())
	// Ann: rounds 1 to 7 made, but round 4 not her own: the best run is 3.
	for r := range 7 {
		makes(g, r, 0)
		g.Rounds[r].Tricks = [engine.Seats]int{0, handSizes[r], 0, 0}
		g.Rounds[r].Bids = [engine.Seats]int{0, 1, 1, 1}
	}
	standIn(g, 0, 3)
	s := compute(ann, g)
	// Ben has all the tricks and bids 1; seats 2 and 3 bid 1 and take none.
	wantRecord(t, "longest run", s.LongestRun, ann, 3, day(1))

	// A run does not go on from one game into the next.
	a := newGame(1, day(1), people())
	makes(a, 24, 1)
	makes(a, 25, 1)
	b := newGame(2, day(2), people())
	makes(b, 0, 1)
	makes(b, 1, 1)
	wantRecord(t, "run over two games", compute(ann, a, b).LongestRun, ben, 2, day(1))

	// A game of mostly stand-in rounds still gives a run.
	c := newGame(3, day(3), people())
	standIn(c, 2, firstRounds(20)...)
	for r := 20; r < 26; r++ {
		makes(c, r, 2)
	}
	wantRecord(t, "run outside a person's game", compute(ann, a, b, c).LongestRun, cat, 6, day(3))
}

func TestHighestBidIsMadeInAnOwnRound(t *testing.T) {
	g := newGame(1, day(1), [engine.Seats]engine.Occupant{added(ai.Random), human(ann), human(ben), added(ai.Random)})
	makesBid(g, 0, 3, 12) // an added AI's
	makesBid(g, 1, 2, 9)  // Ben's, with a stand-in
	standIn(g, 2, 1)
	g.Rounds[2].Bids[1] = 11 // Ann's, not made
	makesBid(g, 3, 1, 4)     // Ann's, made
	s := compute(ann, g)
	wantRecord(t, "highest bid", s.HighestBid, ann, 4, day(1))
}

// The biggest win is a sole winner's margin over the second seat, whoever
// holds that seat. A joint win has none.
func TestBiggestWin(t *testing.T) {
	seats := [engine.Seats]engine.Occupant{human(ann), added(ai.Random), human(ben), human(cat)}
	a := newGame(1, day(1), seats)
	points(a, 0, 100, 90, 10, 0)
	b := newGame(2, day(2), seats)
	points(b, 0, 300, 0, 300, 0)
	s := compute(ann, a, b)
	wantRecord(t, "biggest win", s.BiggestWin, ann, 10, day(1))
	wantNoRecord(t, "biggest win of a joint win alone", compute(ann, b).BiggestWin)

	// An AI's win is nobody's record.
	c := newGame(3, day(3), seats)
	points(c, 0, 0, 500, 10, 0)
	wantNoRecord(t, "biggest win of an added AI", compute(ann, c).BiggestWin)
}

func TestBiggestComeback(t *testing.T) {
	// Ben is 30 behind after round 2 and 10 behind after round 3, then wins.
	a := newGame(1, day(1), people())
	points(a, 0, 20)
	points(a, 1, 10)
	points(a, 2, 0, 20)
	points(a, 3, 0, 25)
	s := compute(ann, a)
	wantRecord(t, "comeback", s.BiggestComeback, ben, 30, day(1))

	// A winner never behind holds none, though level at the start.
	b := newGame(2, day(2), people())
	points(b, 0, 10)
	wantNoRecord(t, "never behind", compute(ann, b).BiggestComeback)

	// A joint winner holds it; the loser who was further behind does not.
	c := newGame(3, day(3), people())
	points(c, 0, 50, 0, 10, 0)
	points(c, 25, 0, 50, 0, 49)
	wantRecord(t, "joint winner's comeback", compute(ann, c).BiggestComeback, ben, 50, day(3))
}

// An equal result does not take a record: it stays with the game that ended
// first, then the lower game id, then the lower seat.
func TestARecordIsNeverEqualled(t *testing.T) {
	score := func(id, on int, seats ...engine.Seat) storage.PlayedGame {
		g := newGame(id, day(on), people())
		for _, seat := range seats {
			g.Rounds[0].Scores[seat] = 80
		}
		return g
	}
	cases := []struct {
		name   string
		games  []storage.PlayedGame
		holder engine.PlayerID
		ended  time.Time
	}{
		{"ended first, whatever the order given", []storage.PlayedGame{score(1, 5, 0), score(2, 3, 2)}, cat, day(3)},
		{"then the lower id", []storage.PlayedGame{score(9, 3, 0), score(4, 3, 3)}, don, day(3)},
		{"then the lower seat", []storage.PlayedGame{score(1, 3, 3, 1)}, ben, day(3)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			games := slices.Clone(c.games)
			for range 2 {
				wantRecord(t, "highest score", compute(ann, games...).HighestScore, c.holder, 80, c.ended)
				slices.Reverse(games)
			}
		})
	}
}

// Every offered personality is listed, in order, with its current version.
func TestEveryPersonalityIsListed(t *testing.T) {
	s := compute(ann)
	var got []string
	for _, a := range s.AIs {
		got = append(got, a.Personality)
		version, _ := ai.Version(a.Personality)
		name, _ := ai.Name(a.Personality)
		if a.Version != version || a.Name != name {
			t.Errorf("%s: %q version %v, want %q version %v", a.Personality, a.Name, a.Version, name, version)
		}
	}
	if !slices.Equal(got, ai.Personalities()) {
		t.Errorf("listed %v, want %v", got, ai.Personalities())
	}
}

// Picks count the added AIs' seats of offered personalities, at any version
// and difficulty. A stand-in's seat and an unoffered personality are left
// out.
func TestPickedShares(t *testing.T) {
	old := added(ai.Reckoner)
	old.Version.Major += 7
	old.Difficulty = "weak"
	a := newGame(1, day(1), [engine.Seats]engine.Occupant{added(ai.Reckoner), old, added(ai.Random), added("retired")})
	b := newGame(2, day(2), [engine.Seats]engine.Occupant{human(ann), leftBy(ben, ai.Random), leftBy(cat, ai.Reckoner), added("retired")})
	s := compute(ann, a, b)
	for _, got := range s.AIs {
		var want stats.Tally
		switch got.Personality {
		case ai.Reckoner:
			want = tally(2, 3)
		case ai.Random:
			want = tally(1, 3)
		default:
			want = tally(0, 3)
		}
		if got.Picked != want {
			t.Errorf("%s picked %v, want %v", got.Personality, got.Picked, want)
		}
	}
}

// Results are of the seats stamped with the current version, whatever the
// difficulty.
func TestAIResultsAreOfTheCurrentVersion(t *testing.T) {
	weak := added(ai.Random)
	weak.Difficulty = "weak"
	minor := added(ai.Random)
	minor.Version.Minor++
	major := added(ai.Random)
	major.Version.Major++
	a := newGame(1, day(1), [engine.Seats]engine.Occupant{added(ai.Random), weak, minor, major})
	points(a, 0, 40, 40, 90, 10)
	b := newGame(2, day(2), [engine.Seats]engine.Occupant{added(ai.Random), leftBy(ann, ai.Random), human(ben), human(cat)})
	points(b, 0, 70, 500, 70, 0)
	// The stand-in's seat also wins game 3 alone.
	standIn(b, 1, firstRounds(engine.Rounds)...)
	makes(b, 0, 0)
	s := compute(ann, a, b)
	got := aiOf(t, s, ai.Random)
	// Three seats: 40 and 40 in game 1, won by the minor version's 90; 70 in
	// game 2, won by the stand-in's 500.
	if want := (stats.Mean{Total: 150, Count: 3}); got.Score != want {
		t.Errorf("score %v, want %v", got.Score, want)
	}
	if want := tally(0, 3); got.Won != want {
		t.Errorf("won %v, want %v", got.Won, want)
	}
	// Seat 0 takes every trick and bids 1, except in round 1 of game 2, where
	// it bids the 13 it takes. Seat 1 of game 1 bids 1 and takes none.
	if want := tally(1, 78); got.Made != want {
		t.Errorf("made %v, want %v", got.Made, want)
	}
}

func TestAIWinsIncludeJointWins(t *testing.T) {
	a := newGame(1, day(1), [engine.Seats]engine.Occupant{added(ai.Random), added(ai.Reckoner), human(ann), human(ben)})
	points(a, 0, 60, 10, 60, 0)
	s := compute(ann, a)
	if got := aiOf(t, s, ai.Random).Won; got != tally(1, 1) {
		t.Errorf("a joint winner won %v, want 1 of 1", got)
	}
	if got := aiOf(t, s, ai.Reckoner).Won; got != tally(0, 1) {
		t.Errorf("a loser won %v, want 0 of 1", got)
	}
}

// Each pairing of a person's game with an added AI's seat counts once; a
// level score is not a win.
func TestHowOftenPeopleBeatAnAI(t *testing.T) {
	a := newGame(1, day(1), [engine.Seats]engine.Occupant{
		human(ann), added(ai.Reckoner), added(ai.Reckoner), added(ai.Reckoner),
	})
	points(a, 0, 50, 49, 50, 51)
	old := added(ai.Reckoner)
	old.Version.Major++
	b := newGame(2, day(2), [engine.Seats]engine.Occupant{human(ben), human(cat), added(ai.Reckoner), old})
	points(b, 0, 30, 10, 20, 0)
	s := compute(ann, a, b)
	// Ben beats the current seat of game 2 and Cat does not.
	wantCompared(t, "beaten", aiOf(t, s, ai.Reckoner).Beaten, tally(1, 2), tally(1, 3))
}
