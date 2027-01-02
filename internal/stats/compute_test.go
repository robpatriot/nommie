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
