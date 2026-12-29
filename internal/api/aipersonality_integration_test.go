//go:build integration

package api_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// Criterion 8: a seat whose stored label is no personality carries the label
// as stored and an empty name, and a pregame lists it as not offered. Every
// phase shows the same.
func TestASeatOfNoPersonalityCarriesItsLabelAndNoName(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host := e.person("Hana")
	id := e.pregameWithAIs(host)
	e.setSeat(id, 2, "ai_personality", "Retired-1")

	check := func(where string, seats []*nommiev1.Occupant) {
		t.Helper()
		a := seats[2].GetAi()
		if a == nil || a.GetPersonality() != "Retired-1" || a.GetName() != "" {
			t.Errorf("%s: seat 3 is %v, want label Retired-1 and no name", where, seats[2])
		}
		for _, i := range []int{1, 3} {
			if b := seats[i].GetAi(); b == nil || b.GetPersonality() != "random" || b.GetName() != "Random" {
				t.Errorf("%s: seat %d is %v, want Random", where, i+1, seats[i])
			}
		}
	}
	snap := host.game(id)
	var seats []*nommiev1.Occupant
	for _, s := range pregameOf(t, snap).GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	check("pregame", seats)
	if got := pregameOf(t, snap).GetUnofferedAiSeats(); len(got) != 1 || got[0] != nommiev1.Seat_SEAT_3 {
		t.Errorf("unoffered_ai_seats = %v, want [SEAT_3]", got)
	}

	lobby := e.watchLobby(host, "")
	lists := lobby.requireLobby(games(id), nil, nil)
	check("lobby", lists.GetMyGames()[0].GetSeats())
}

// Criterion 9: every viewer of a pregame sees the offered list, the entries of
// ai.Offered() in the same order.
func TestAPregameCarriesTheOfferedListForEveryViewer(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host, bo, eve := g.person("Hana"), g.person("Bo"), g.person("Eve")
	id, _ := host.create("table")
	gok(bo, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: host.current(id)})

	want := ai.Offered()
	if len(want) == 0 {
		t.Fatal("ai offers nothing")
	}
	wireDifficulty := map[string]nommiev1.AiDifficulty{
		ai.Strong: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG,
		ai.Medium: nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM,
		ai.Weak:   nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK,
	}
	for _, viewer := range []*gamer{host, bo, eve} {
		got := pregameOf(t, viewer.game(id)).GetOfferedAi()
		if len(got) != len(want) {
			t.Fatalf("%s sees %d offers, want %d", viewer.name, len(got), len(want))
		}
		for i, w := range want {
			o := got[i]
			if o.GetPersonality() != w.Personality || o.GetName() != w.Name || len(o.GetDifficulties()) != len(w.Difficulties) {
				t.Errorf("%s: offer %d is %v, want %+v", viewer.name, i, o, w)
				continue
			}
			for j, d := range w.Difficulties {
				if o.GetDifficulties()[j] != wireDifficulty[d] {
					t.Errorf("%s: offer %d difficulty %d is %v, want %v", viewer.name, i, j, o.GetDifficulties()[j], wireDifficulty[d])
				}
			}
		}
	}

	// As the plan states today's list.
	first := pregameOf(t, host.game(id)).GetOfferedAi()
	if len(first) != 5 ||
		first[0].GetPersonality() != "reckoner" || first[0].GetName() != "Reckoner" ||
		len(first[0].GetDifficulties()) != 1 || first[0].GetDifficulties()[0] != dStrong ||
		first[1].GetPersonality() != "strategist" || first[1].GetName() != "Strategist" ||
		len(first[1].GetDifficulties()) != 1 || first[1].GetDifficulties()[0] != dStrong ||
		first[2].GetPersonality() != "tactician" || first[2].GetName() != "Tactician" ||
		len(first[2].GetDifficulties()) != 1 || first[2].GetDifficulties()[0] != dStrong ||
		first[3].GetPersonality() != "heuristic" || first[3].GetName() != "Heuristic" ||
		len(first[3].GetDifficulties()) != 1 || first[3].GetDifficulties()[0] != dStrong ||
		first[4].GetPersonality() != "random" || first[4].GetName() != "Random" ||
		len(first[4].GetDifficulties()) != 3 || first[4].GetDifficulties()[0] != dStrong ||
		first[4].GetDifficulties()[1] != dMedium || first[4].GetDifficulties()[2] != dWeak {
		t.Errorf("the offered list is %v", first)
	}
}

// Criterion 10: a label and difficulty that are offered succeed and the seat
// is stamped with the personality's current version.
func TestAnOfferedPairIsStampedWithTheCurrentVersion(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")
	for _, o := range ai.Offered() {
		want, _ := ai.Version(o.Personality)
		for _, d := range o.Difficulties {
			wd := map[string]nommiev1.AiDifficulty{
				ai.Strong: dStrong, ai.Medium: dMedium, ai.Weak: dWeak,
			}[d]
			gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: o.Personality, Difficulty: wd})
			a := pregameOf(t, host.game(id)).GetSeats()[1].GetOccupant().GetAi()
			if a.GetPersonality() != o.Personality || a.GetName() != o.Name || a.GetDifficulty() != wd ||
				a.GetVersion().GetMajor() != int32(want.Major) || a.GetVersion().GetMinor() != int32(want.Minor) {
				t.Errorf("AddAI %s/%s: seat shows %v, want version %+v", o.Personality, d, a, want)
			}
			gok(host, g.client.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: host.current(id), Seat: seat2})
		}
	}
}

// Criterion 10: a label that is no personality, the empty one included, is
// refused for the field personality, and nothing is stored.
func TestALabelThatIsNoPersonalityIsRefusedForPersonality(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dStrong})
	before := host.game(id)
	v := before.GetVersion()

	for _, label := range []string{"", "nobody", "Random", "RECKONER", " random", "random ", "AI_PERSONALITY_RANDOM"} {
		_, err := gcall(host, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: label, Difficulty: dStrong})
		refused(t, err, wantInvalid("personality"))
		_, err = gcall(host, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: v, Seat: seat2, Personality: label, Difficulty: dStrong})
		refused(t, err, wantInvalid("personality"))
		host.unchanged(id, before)
	}
}

// Criterion 10: a personality at a difficulty it is not offered at is refused
// for the field difficulty, whatever the label's own kind.
func TestAPersonalityAtADifficultyNotOfferedIsRefusedForDifficulty(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dStrong})
	before := host.game(id)
	v := before.GetVersion()

	for _, o := range ai.Offered() {
		for wd, name := range map[nommiev1.AiDifficulty]string{dStrong: ai.Strong, dMedium: ai.Medium, dWeak: ai.Weak} {
			if ai.Offers(o.Personality, name) {
				continue
			}
			_, err := gcall(host, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: o.Personality, Difficulty: wd})
			refused(t, err, wantInvalid("difficulty"))
			_, err = gcall(host, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: v, Seat: seat2, Personality: o.Personality, Difficulty: wd})
			refused(t, err, wantInvalid("difficulty"))
			host.unchanged(id, before)
		}
	}
}
