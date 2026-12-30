package stats_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/stats"
	"github.com/robpatriot/nommie/internal/storage"
)

// league builds games of one person against three added AIs, so that each
// person's figures can be set apart from everyone else's.
type league struct {
	games []storage.PlayedGame
	names map[engine.PlayerID]string
}

// seatOf is the seat of the person in a league game. Seat 0 takes every trick
// and chooses the trump unless a test says otherwise.
const seatOf = 1

// play adds n games of the person and returns them, to be changed in place.
func (l *league) play(person engine.PlayerID, n int) []storage.PlayedGame {
	if l.names == nil {
		l.names = map[engine.PlayerID]string{}
	}
	l.names[person] = nameOf(person)
	first := len(l.games)
	for range n {
		g := newGame(len(l.games)+1, day(len(l.games)+1), [engine.Seats]engine.Occupant{
			added(ai.Reckoner), human(person), added(ai.Reckoner), added(ai.Reckoner),
		})
		g.Names = l.names
		l.games = append(l.games, g)
	}
	return l.games[first:]
}

func nameOf(p engine.PlayerID) string { return fmt.Sprintf("Person %d", p) }

// scored gives each game the person's final score, and the best of the others.
func scored(games []storage.PlayedGame, score, rival int) {
	for _, g := range games {
		points(g, 0, rival, score)
	}
}

func place(position int, p engine.PlayerID, total, games, won int) stats.Place {
	return stats.Place{
		Position: position, Player: p, Name: nameOf(p),
		Score: stats.Mean{Total: total, Count: games}, Won: tally(won, games),
	}
}

func wantPlaces(t *testing.T, got []stats.Place, want ...stats.Place) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("places %+v, want %+v", got, want)
	}
}

// The leaderboard ranks by average final score over the person's games alone.
// Averages that only round alike differ, equal ones share a position, and
// those are listed by games and then user id.
func TestLeaderboard(t *testing.T) {
	const eve, fay, gil, hal, ivy, jay engine.PlayerID = 31, 32, 33, 34, 35, 36
	var l league

	scored(l.play(ivy, 5), 50, 0)

	// 501 over 5: 100.2. Three wins, a shared one and a loss.
	g := l.play(eve, 5)
	scored(g[:3], 100, 0)
	scored(g[3:4], 100, 100)
	scored(g[4:], 101, 200)

	// 601 over 6 and 1202 over 12 are equal, and round to 100.2 as well.
	g = l.play(fay, 6)
	scored(g[:5], 100, 500)
	scored(g[5:], 101, 500)
	g = l.play(gil, 12)
	scored(g[:10], 100, 0)
	scored(g[10:], 101, 0)

	// A game with 13 own rounds of Fay's is not hers.
	g = l.play(fay, 1)
	scored(g, 999, 0)
	standIn(g[0], seatOf, firstRounds(13)...)

	// A game with 14 own rounds is Hal's, with what the stand-in scored.
	g = l.play(hal, 5)
	scored(g, 50, 0)
	standIn(g[4], seatOf, firstRounds(12)...)

	// Four games of his own are one too few, however well they went.
	scored(l.play(jay, 4), 900, 0)
	g = l.play(jay, 1)
	scored(g, 900, 0)
	standIn(g[0], seatOf, firstRounds(13)...)

	got := compute(eve, l.games...).Leaderboard
	wantPlaces(t, got.Places,
		place(1, eve, 501, 5, 4),
		place(2, gil, 1202, 12, 12),
		place(2, fay, 601, 6, 0),
		place(4, hal, 250, 5, 5),
		place(4, ivy, 250, 5, 5),
	)
}

// Nobody below the first 5 is named but the viewer, so that nobody is shown as
// last.
func TestLeaderboardNamesOnlyTheFirstPlacesAndTheViewer(t *testing.T) {
	// In rank order. The fifth and sixth have equal averages.
	ids := []engine.PlayerID{48, 47, 43, 44, 41, 42, 46, 45}
	averages := []int{80, 70, 60, 50, 40, 40, 30, 20}
	const short, stranger engine.PlayerID = 49, 99

	var l league
	for i, id := range ids {
		scored(l.play(id, 5), averages[i], 0)
	}
	scored(l.play(short, 4), 999, 0)
	g := l.play(short, 1)
	scored(g, 999, 0)
	standIn(g[0], seatOf, firstRounds(13)...)

	row := func(position, i int) stats.Place { return place(position, ids[i], 5*averages[i], 5, 5) }
	first := []stats.Place{row(1, 0), row(2, 1), row(3, 2), row(4, 3), row(5, 4)}

	type viewerCase struct {
		name   string
		viewer engine.PlayerID
		games  int
		below  []stats.Place
	}
	cases := []viewerCase{
		{"level with the fifth, below it", ids[5], 5, []stats.Place{row(5, 5)}},
		{"seventh", ids[6], 5, []stats.Place{row(7, 6)}},
		{"last", ids[7], 5, []stats.Place{row(8, 7)}},
		{"not qualifying", short, 4, nil},
		{"no games", stranger, 0, nil},
	}
	for _, id := range ids[:5] {
		cases = append(cases, viewerCase{fmt.Sprintf("listed %d", id), id, 5, nil})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := compute(c.viewer, l.games...).Leaderboard
			wantPlaces(t, got.Places, append(slices.Clone(first), c.below...)...)
			if got.GamesNeeded != 5 || got.ViewerGames != c.games {
				t.Errorf("the viewer has %d of %d games, want %d of 5", got.ViewerGames, got.GamesNeeded, c.games)
			}
		})
	}

	t.Run("no finished game", func(t *testing.T) {
		got := compute(stranger).Leaderboard
		wantPlaces(t, got.Places)
		if got.GamesNeeded != 5 || got.ViewerGames != 0 {
			t.Errorf("the viewer has %d of %d games, want 0 of 5", got.ViewerGames, got.GamesNeeded)
		}
	})
}

// choose has the person pick the trump in each of the rounds (from 0).
func choose(g storage.PlayedGame, trump engine.Trump, rounds ...int) {
	for _, r := range rounds {
		g.Rounds[r].TrumpSeat = seatOf
		g.Rounds[r].Trump = trump
	}
}

// bids sets what the person bids in the round (from 0). They take no trick, so
// only a bid of 0 is made.
func bids(g storage.PlayedGame, round, bid int) { g.Rounds[round].Bids[seatOf] = bid }

func character(p engine.PlayerID, count, of int) *stats.Character {
	return &stats.Character{Holder: p, Name: nameOf(p), Share: tally(count, of)}
}

func devotee(p engine.PlayerID, count, of int, trump engine.Trump) *stats.Character {
	c := character(p, count, of)
	c.Trump = trump
	return c
}

func wantCharacters(t *testing.T, got *stats.Characters, want stats.Characters) {
	t.Helper()
	if got == nil {
		t.Fatal("the characters are unset")
	}
	for _, c := range []struct {
		what      string
		got, want *stats.Character
	}{
		{"boldest", got.Boldest, want.Boldest},
		{"most cautious", got.MostCautious, want.MostCautious},
		{"zero specialist", got.ZeroSpecialist, want.ZeroSpecialist},
		{"trump devotee", got.TrumpDevotee, want.TrumpDevotee},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.what, c.got, c.want)
		}
	}
}

// Every game starts with the person bidding 1 in each round, 26 tricks of the
// 184 cards held.
func TestCharacters(t *testing.T) {
	const ann2, bea, cal, dan, dot engine.PlayerID = 61, 62, 63, 64, 65
	var l league

	// Ann and Bea are level as boldest, at 38 of 184 a game, and Bea has more
	// games. They are level for the trump too, at 10 of 20 and 12 of 24.
	annGames := l.play(ann2, 5)
	for _, g := range annGames {
		bids(g, 0, 13)
	}
	choose(annGames[0], engine.TrumpDiamonds, firstRounds(10)...)
	choose(annGames[1], engine.TrumpClubs, firstRounds(10)...)

	// Bea's half is the same as Ann's, and hearts is listed before clubs.
	beaGames := l.play(bea, 6)
	for _, g := range beaGames {
		bids(g, 0, 13)
	}
	choose(beaGames[0], engine.TrumpClubs, firstRounds(12)...)
	choose(beaGames[1], engine.TrumpHearts, firstRounds(12)...)

	// Cal and Dan are level as most cautious, at 25 of 184 a game, and each
	// made one zero bid a game. Cal has the lower id. Cal's 19 choices are one
	// too few.
	calGames := l.play(cal, 5)
	for _, g := range calGames {
		bids(g, 0, 0)
	}
	choose(calGames[0], engine.TrumpSpades, firstRounds(19)...)

	// Dan's other zero bid is missed, so it does not count.
	for _, g := range l.play(dan, 5) {
		bids(g, 0, 0)
		bids(g, 1, 0)
		g.Rounds[1].Tricks = [engine.Seats]int{handSizes[1] - 1, 1, 0, 0}
		bids(g, 2, 2)
	}

	// Dot would hold all but the cautious one, with a fifth game.
	for _, g := range l.play(dot, 4) {
		for r := range engine.Rounds {
			if r < 13 {
				bids(g, r, 0)
			} else {
				bids(g, r, handSizes[r])
			}
		}
		choose(g, engine.TrumpSpades, firstRounds(engine.Rounds)...)
	}

	want := stats.Characters{
		Boldest:        character(bea, 6*38, 6*184),
		MostCautious:   character(cal, 5*25, 5*184),
		ZeroSpecialist: character(cal, 5, 5*26),
		TrumpDevotee:   devotee(bea, 12, 24, engine.TrumpHearts),
	}
	for _, viewer := range []engine.PlayerID{ann2, bea, dan, dot, 99} {
		wantCharacters(t, compute(viewer, l.games...).Characters, want)
	}
}

func TestWhoseRoundsMakeCharacters(t *testing.T) {
	const kim, lee engine.PlayerID = 71, 72

	t.Run("one person qualifies", func(t *testing.T) {
		var l league
		l.play(kim, 5)
		l.play(lee, 4)
		if got := compute(kim, l.games...).Characters; got != nil {
			t.Errorf("characters %+v, want unset", *got)
		}
	})

	// Own rounds of a game that is not the person's count, and the stand-in's
	// rounds of it do not.
	t.Run("own rounds outside a person's games", func(t *testing.T) {
		var l league
		l.play(kim, 5)
		leeGames := l.play(lee, 5)
		choose(leeGames[0], engine.TrumpSpades, firstRounds(10)...)

		g := l.play(lee, 1)[0]
		standIn(g, seatOf, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25)
		bids(g, 0, 0)
		bids(g, 1, 12)
		choose(g, engine.TrumpSpades, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11)
		for r := 13; r < engine.Rounds; r++ {
			bids(g, r, 0)
		}
		choose(g, engine.TrumpClubs, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22)

		// Its 13 own rounds hold 92 cards, and Lee bid 23 tricks in them.
		wantCharacters(t, compute(kim, l.games...).Characters, stats.Characters{
			Boldest:        character(lee, 5*26+23, 5*184+92),
			MostCautious:   character(kim, 5*26, 5*184),
			ZeroSpecialist: character(lee, 1, 5*26+13),
			TrumpDevotee:   devotee(lee, 20, 20, engine.TrumpSpades),
		})
	})
}
