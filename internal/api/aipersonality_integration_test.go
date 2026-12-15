//go:build integration

package api_test

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// requireLabelAndName requires every AI among the occupants to carry the
// label and the name given for its seat, and returns how many there were.
func requireLabelAndName(t *testing.T, where string, seats []*nommiev1.Occupant, label, name string) int {
	t.Helper()
	n := 0
	for i, o := range seats {
		a := o.GetAi()
		if a == nil {
			continue
		}
		n++
		if a.GetPersonality() != label || a.GetName() != name {
			t.Errorf("%s: the AI in seat %d carries %q/%q, want %q/%q", where, i+1, a.GetPersonality(), a.GetName(), label, name)
		}
	}
	return n
}

// Criterion 8: in a snapshot, in the lobby's lists and in a finished game an
// AI seat carries its stored label and its name.
func TestAnAISeatCarriesItsLabelAndNameEverywhere(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host := e.person("Hana")
	id := e.pregameWithAIs(host) // three Random seats

	// The host's own seat holds a human; the three others are Random.
	pre := host.game(id)
	var seats []*nommiev1.Occupant
	for _, s := range pregameOf(t, pre).GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	if n := requireLabelAndName(t, "pregame", seats, "random", "Random"); n != 3 {
		t.Fatalf("pregame: %d AI seats, want 3", n)
	}

	lobby := e.watchLobby(host, "")
	lists := lobby.requireLobby(games(id), nil, nil)
	if n := requireLabelAndName(t, "lobby", lists.GetMyGames()[0].GetSeats(), "random", "Random"); n != 3 {
		t.Errorf("lobby: %d AI seats, want 3", n)
	}

	gok(host, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, e.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	// The host's seat is human, so the stand-in is not yet there.
	if n := requireLabelAndName(t, "started", occupantsOfAny(host.game(id)), "random", "Random"); n != 3 {
		t.Errorf("started: %d AI seats, want 3", n)
	}

	storagetest.Advance(t, e.acc.pool, storage.GameID(id), time.Now(), storagetest.Finished)
	page, err := host.listFinished(10, "")
	if err != nil {
		t.Fatalf("listing the finished games: %v", err)
	}
	if len(page.GetGames()) != 1 {
		t.Fatalf("%d finished games listed, want 1", len(page.GetGames()))
	}
	var finished []*nommiev1.Occupant
	for _, s := range page.GetGames()[0].GetSeats() {
		finished = append(finished, s.GetOccupant())
	}
	if n := requireLabelAndName(t, "finished list", finished, "random", "Random"); n != 3 {
		t.Errorf("finished list: %d AI seats, want 3", n)
	}
	if n := requireLabelAndName(t, "finished game", occupantsOfAny(host.game(id)), "random", "Random"); n != 3 {
		t.Errorf("finished game: %d AI seats, want 3", n)
	}
}

// Criterion 8: a Reckoner seat carries "reckoner" and "Reckoner".
func TestAReckonerSeatCarriesItsLabelAndName(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pReckoner, Difficulty: dStrong})
	var seats []*nommiev1.Occupant
	for _, s := range pregameOf(t, host.game(id)).GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	if n := requireLabelAndName(t, "pregame", seats, "reckoner", "Reckoner"); n != 1 {
		t.Fatalf("%d AI seats, want 1", n)
	}
}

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

// Criterion 10: a very long label is refused the same way.
func TestAVeryLongLabelIsRefusedForPersonality(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, v := host.create("table")
	before := host.game(id)
	long := make([]byte, 10000)
	for i := range long {
		long[i] = 'x'
	}
	_, err := gcall(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: string(long), Difficulty: dStrong})
	refused(t, err, wantInvalid("personality"))
	host.unchanged(id, before)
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

// Criterion 10: an unspecified or undefined difficulty is refused before the
// game is read, so a missing game or a missing version does not change it.
func TestAnUnspecifiedDifficultyIsRefusedBeforeTheGameIsRead(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	host := g.person("Hana")
	for _, d := range []nommiev1.AiDifficulty{0, 9} {
		for _, label := range []string{pRandom, "", "nobody"} {
			_, err := gcall(host, c.AddAI, &nommiev1.AddAIRequest{GameId: missingGameID, Version: 1, Personality: label, Difficulty: d})
			refused(t, err, wantInvalid("difficulty"))
			_, err = gcall(host, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: missingGameID, Version: 0, Seat: seat2, Personality: label, Difficulty: d})
			refused(t, err, wantInvalid("difficulty"))
		}
	}
}

// Criterion 10: a request with no version, a stale version or a missing game
// is refused for that, whatever its label.
func TestAMissingOrStaleVersionOrGameIsRefusedWhateverTheLabel(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dStrong})
	before := host.game(id)
	current := before.GetVersion()

	for _, label := range []string{"", "nobody", pRandom, pReckoner} {
		for _, d := range []nommiev1.AiDifficulty{dStrong, dWeak} {
			add := func(v, game int64) error {
				return call1(host, c.AddAI, &nommiev1.AddAIRequest{GameId: game, Version: v, Personality: label, Difficulty: d})
			}
			change := func(v, game int64) error {
				return call1(host, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: game, Version: v, Seat: seat2, Personality: label, Difficulty: d})
			}
			for _, do := range []func(v, game int64) error{add, change} {
				refused(t, do(0, id), wantInvalid("version"))
				refused(t, do(current-1, id), wantConflict(current-1, current))
				refused(t, do(1, missingGameID), wantNotFound)
				host.unchanged(id, before)
			}
		}
	}
}

// Criterion 10: ChangeAI with an offered pair succeeds and stamps the seat's
// version, for each offered pair.
func TestChangeAIToEveryOfferedPairSucceeds(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dWeak})
	wire := map[string]nommiev1.AiDifficulty{ai.Strong: dStrong, ai.Medium: dMedium, ai.Weak: dWeak}
	for _, o := range ai.Offered() {
		want, _ := ai.Version(o.Personality)
		for _, d := range o.Difficulties {
			gok(host, g.client.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: host.current(id), Seat: seat2, Personality: o.Personality, Difficulty: wire[d]})
			a := pregameOf(t, host.game(id)).GetSeats()[1].GetOccupant().GetAi()
			if a.GetPersonality() != o.Personality || a.GetName() != o.Name || a.GetDifficulty() != wire[d] ||
				a.GetVersion().GetMajor() != int32(want.Major) || a.GetVersion().GetMinor() != int32(want.Minor) {
				t.Errorf("ChangeAI %s/%s: seat shows %v", o.Personality, d, a)
			}
		}
	}
}
