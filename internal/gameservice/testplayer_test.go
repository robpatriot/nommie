//go:build integration

package gameservice_test

import (
	mathrand "math/rand/v2"
	"sync/atomic"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
)

// countingPlayer plays as firstAllowed and counts the moves it makes.
type countingPlayer struct {
	moves atomic.Int64
}

func (p *countingPlayer) Bid(v engine.BiddingView, rng *mathrand.Rand) int {
	p.moves.Add(1)
	return firstAllowed{}.Bid(v, rng)
}

func (p *countingPlayer) ChooseTrump(v engine.TrumpSelectionView, rng *mathrand.Rand) engine.Trump {
	p.moves.Add(1)
	return firstAllowed{}.ChooseTrump(v, rng)
}

func (p *countingPlayer) PlayCard(v engine.PlayingView, rng *mathrand.Rand) engine.Card {
	p.moves.Add(1)
	return firstAllowed{}.PlayCard(v, rng)
}

// A service built with a player has it make every AI move, whatever
// personality and difficulty the AI seats are labelled with.
func TestAServiceBuiltWithAPlayerMakesEveryAIMoveWithIt(t *testing.T) {
	t.Parallel()
	offers := ai.Offered()
	if len(offers) < 2 {
		t.Fatalf("ai.Offered lists %d personalities, want at least 2 for this test", len(offers))
	}
	player := &countingPlayer{}
	e := newEnvWith(t, player)

	id, host := e.pregame()
	for i := range engine.Seats - 1 {
		o := offers[i%len(offers)]
		e.table(id, host, engine.AddAI{AI: engine.AI{
			Personality: o.Personality,
			Difficulty:  o.Difficulties[0],
		}})
	}
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})

	v := e.view(id, host)
	personalities := map[string]bool{}
	for _, occupant := range seatsOf(t, v.View) {
		if a, ok := occupant.(engine.AI); ok {
			personalities[a.Personality] = true
		}
	}
	if len(personalities) < 2 {
		t.Fatalf("the AI seats hold %d personalities, want at least 2", len(personalities))
	}

	var aiMoves int64
	for range 2000 {
		if roundsCompleted(v.View) >= 1 {
			break
		}
		seat, ok := toAct(v.View)
		if !ok {
			t.Fatalf("no one is to act in a %T", v.View)
		}
		_, isAI := seatsOf(t, v.View)[seat].(engine.AI)
		change, after := e.step(id, host, v)
		if isAI && len(change.Events) > 0 {
			aiMoves++
		}
		v = after
	}
	if roundsCompleted(v.View) < 1 {
		t.Fatal("a round was not completed in 2000 moves")
	}
	if aiMoves == 0 {
		t.Fatal("no AI move was made")
	}
	if got := player.moves.Load(); got != aiMoves {
		t.Fatalf("the given player made %d moves, but %d AI moves were made through AIMove", got, aiMoves)
	}
}
