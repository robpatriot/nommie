//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

const (
	pReckoner = nommiev1.AiPersonality_AI_PERSONALITY_RECKONER
	pRandom   = nommiev1.AiPersonality_AI_PERSONALITY_RANDOM
	dStrong   = nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG
	dMedium   = nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM
	dWeak     = nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK
)

// Criteria 7 and 9 for AddAI and ChangeAI: Reckoner at strong, and Random at
// every difficulty, are accepted and shown in the next snapshot.
func TestReckonerAndRandomAreAcceptedWhereOffered(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana := g.person("Hana")
	id, _ := hana.create("table")

	type pairing struct {
		p nommiev1.AiPersonality
		d nommiev1.AiDifficulty
	}
	offered := []pairing{{pReckoner, dStrong}, {pRandom, dStrong}, {pRandom, dMedium}, {pRandom, dWeak}}

	for _, want := range offered {
		gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: hana.current(id), Personality: want.p, Difficulty: want.d})
		seats := pregameOf(t, hana.game(id)).GetSeats()
		var ai *nommiev1.AiPlayer
		for _, s := range seats[1:] {
			if a := s.GetOccupant().GetAi(); a != nil {
				ai = a
				break
			}
		}
		if ai == nil || ai.GetPersonality() != want.p || ai.GetDifficulty() != want.d {
			t.Errorf("AddAI %v/%v: snapshot shows %v", want.p, want.d, seats)
		}
		gok(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: hana.current(id), Seat: seat2})
	}

	gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: hana.current(id), Personality: pRandom, Difficulty: dWeak})
	for _, want := range append(offered, pairing{pReckoner, dStrong}) {
		gok(hana, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: hana.current(id), Seat: seat2, Personality: want.p, Difficulty: want.d})
		got := pregameOf(t, hana.game(id)).GetSeats()[1].GetOccupant().GetAi()
		if got.GetPersonality() != want.p || got.GetDifficulty() != want.d {
			t.Errorf("ChangeAI %v/%v: snapshot shows %v", want.p, want.d, got)
		}
	}
}

// Criterion 8: Reckoner at medium or weak is refused as an unknown pairing is,
// and the game's version does not change.
func TestReckonerBelowStrongIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana := g.person("Hana")
	id, _ := hana.create("table")
	gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: hana.current(id), Personality: pRandom, Difficulty: dStrong})
	before := hana.game(id)

	for _, d := range []nommiev1.AiDifficulty{dMedium, dWeak} {
		_, err := gcall(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: before.GetVersion(), Personality: pReckoner, Difficulty: d})
		refused(t, err, wantInvalid("difficulty"))
		_, err = gcall(hana, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: before.GetVersion(), Seat: seat2, Personality: pReckoner, Difficulty: d})
		refused(t, err, wantInvalid("difficulty"))
		if got := hana.current(id); got != before.GetVersion() {
			t.Errorf("version is %d after a refusal, want %d", got, before.GetVersion())
		}
		hana.unchanged(id, before)
	}
}

// Criterion 10: the seat of a human who leaves a started game is held by the
// strong Reckoner, with the human as its original.
func TestALeaversSeatIsHeldByTheStrongReckoner(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	cat := tb.seats[2]
	gok(cat, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: cat.current(tb.id)})

	stand := occupants(tb.seats[0].game(tb.id))[2].GetAi()
	if stand == nil {
		t.Fatal("seat 3 holds no AI player after its human left")
	}
	if stand.GetPersonality() != pReckoner || stand.GetDifficulty() != dStrong {
		t.Errorf("stand-in is %v/%v, want RECKONER/STRONG", stand.GetPersonality(), stand.GetDifficulty())
	}
	if stand.GetOriginal().GetUserId() != cat.id {
		t.Errorf("stand-in's original is %v, want user %d", stand.GetOriginal(), cat.id)
	}
}
