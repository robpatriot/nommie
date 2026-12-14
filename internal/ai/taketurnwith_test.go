package ai_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"sync"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

// recorder wraps a player and notes the seat of every view it is shown.
type recorder struct {
	inner ai.Player
	mu    sync.Mutex
	seats []engine.Seat
	bad   int
}

func (r *recorder) note(v interface{ Phase() engine.Phase }, seat engine.Viewer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := seat.Seat()
	if !ok {
		r.bad++
		return
	}
	r.seats = append(r.seats, s)
}

func (r *recorder) Bid(v engine.BiddingView, rng *rand.Rand) int {
	r.note(v, v.Viewer)
	return r.inner.Bid(v, rng)
}

func (r *recorder) ChooseTrump(v engine.TrumpSelectionView, rng *rand.Rand) engine.Trump {
	r.note(v, v.Viewer)
	return r.inner.ChooseTrump(v, rng)
}

func (r *recorder) PlayCard(v engine.PlayingView, rng *rand.Rand) engine.Card {
	r.note(v, v.Viewer)
	return r.inner.PlayCard(v, rng)
}

// brokenBidder panics or gives an out-of-range bid.
type brokenBidder struct {
	ai.Player
	panics bool
}

func (b brokenBidder) Bid(engine.BiddingView, *rand.Rand) int {
	if b.panics {
		panic("boom")
	}
	return 1 << 20
}

func reckonerPlayers() [engine.Seats]ai.Player {
	var p [engine.Seats]ai.Player
	for i := range p {
		p[i] = reckoner.New(reckoner.DefaultSettings())
	}
	return p
}

func TestTakeTurnWithNilPlayersMatchesTakeTurn(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		states := playOut(t, start(t, seedGen().Draw(t, "seed"), allDefault()))
		state := states[rapid.IntRange(0, len(states)-2).Draw(t, "step")]
		want, err1 := ai.TakeTurn(state)
		got, err2 := ai.TakeTurnWith(state, [engine.Seats]ai.Player{})
		if err1 != nil || err2 != nil {
			t.Fatalf("errors: %v, %v", err1, err2)
		}
		if !reflect.DeepEqual(want, got) {
			t.Fatal("TakeTurnWith with no players differs from TakeTurn")
		}
	})
}

func TestTakeTurnWithNotAITurn(t *testing.T) {
	t.Parallel()
	players := reckonerPlayers()

	human := start(t, engine.Seed{1}, humanSeated())
	for {
		seat, _ := engine.ToAct(human)
		if seat == 0 {
			break
		}
		turn, err := ai.TakeTurn(human)
		if err != nil {
			t.Fatal(err)
		}
		human = turn.State
	}
	pregame, err := engine.NewPregame(engine.Seed{1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	states := playOut(t, start(t, engine.Seed{3}, allDefault()))
	finished := states[len(states)-1]

	for name, state := range map[string]engine.State{"human": human, "pregame": pregame, "finished": finished} {
		if _, err := ai.TakeTurnWith(state, players); !errors.Is(err, ai.ErrNotAITurn) {
			t.Errorf("%s: err = %v, want ErrNotAITurn", name, err)
		}
	}
}

func TestTakeTurnWithGivenPlayerSeesOnlyItsSeat(t *testing.T) {
	t.Parallel()
	const given = engine.Seat(2)
	rec := &recorder{inner: reckoner.New(reckoner.DefaultSettings())}
	var players [engine.Seats]ai.Player
	players[given] = rec

	state := start(t, engine.Seed{7}, allDefault())
	turns := 0
	for state.Phase() != engine.PhaseFinished {
		seat, _ := engine.ToAct(state)
		before := len(rec.seats)
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil || turn.Fault != nil {
			t.Fatalf("err %v, fault %v", err, turn.Fault)
		}
		called := len(rec.seats) - before
		if seat == given {
			if called != 1 {
				t.Fatalf("given player called %d times on its own turn", called)
			}
			turns++
		} else if called != 0 {
			t.Fatalf("given player called on seat %d's turn", seat)
		}
		state = turn.State
	}
	if turns == 0 {
		t.Fatal("seat never acted")
	}
	if rec.bad != 0 {
		t.Fatalf("%d views were not for a seat", rec.bad)
	}
	for _, s := range rec.seats {
		if s != given {
			t.Fatalf("given player was shown seat %d's view", s)
		}
	}
}

func TestTakeTurnWithGivenPlayerFaultsFallBack(t *testing.T) {
	t.Parallel()
	for name, broken := range map[string]brokenBidder{
		"panic":   {Player: reckoner.New(reckoner.DefaultSettings()), panics: true},
		"illegal": {Player: reckoner.New(reckoner.DefaultSettings())},
	} {
		state := start(t, engine.Seed{4}, allDefault())
		seat, _ := engine.ToAct(state)
		var players [engine.Seats]ai.Player
		players[seat] = broken
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if turn.Fault == nil {
			t.Errorf("%s: Fault not set", name)
		}
		if turn.State == nil || reflect.DeepEqual(turn.State, state) {
			t.Errorf("%s: no move was played", name)
		}
	}
}

func TestTakeTurnWithIsRepeatableAndPure(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		seed := seedGen().Draw(t, "seed")
		all := playOut(t, start(t, seed, allDefault()))
		other := playOut(t, start(t, seed, allDefault()))
		step := rapid.IntRange(0, len(all)-2).Draw(t, "step")
		state := all[step]
		players := reckonerPlayers()
		first, err1 := ai.TakeTurnWith(state, players)
		second, err2 := ai.TakeTurnWith(state, players)
		if err1 != nil || err2 != nil {
			t.Fatalf("errors: %v, %v", err1, err2)
		}
		if !reflect.DeepEqual(first, second) {
			t.Fatal("two calls on the same state differ")
		}
		if !reflect.DeepEqual(state, other[step]) {
			t.Fatal("TakeTurnWith changed the state it was given")
		}
	})
}

func playWith(t reporter, seed engine.Seed, players [engine.Seats]ai.Player) []engine.State {
	t.Helper()
	state := start(t, seed, allDefault())
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil || turn.Fault != nil {
			t.Fatalf("err %v, fault %v", err, turn.Fault)
		}
		state = turn.State
		states = append(states, state)
	}
	return states
}

func TestTakeTurnWithWholeGameReplays(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds[:3] {
		a := playWith(t, seed, reckonerPlayers())
		b := playWith(t, seed, reckonerPlayers())
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %v: same seed and players gave different games", seed[0])
		}
	}
}
