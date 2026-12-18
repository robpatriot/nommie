package ai_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
)

func seedGen() *rapid.Generator[engine.Seed] {
	return rapid.Custom(func(t *rapid.T) engine.Seed {
		return engine.Seed([32]byte(rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(t, "seed")))
	})
}

func allDefault() [engine.Seats]engine.Occupant {
	var seats [engine.Seats]engine.Occupant
	for i := range seats {
		seats[i] = ai.Default()
	}
	return seats
}

// reporter is what both *testing.T and *rapid.T offer.
type reporter interface {
	Helper()
	Fatalf(format string, args ...any)
	Fatal(args ...any)
}

func start(tb reporter, seed engine.Seed, seats [engine.Seats]engine.Occupant) engine.State {
	tb.Helper()
	s, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		tb.Fatalf("StartWithoutPregame: %v", err)
	}
	return s
}

// playOut plays every turn with TakeTurn until the game is finished, checking
// each turn, and returns every state from the start to the end.
func playOut(tb reporter, state engine.State) []engine.State {
	tb.Helper()
	return play(tb, state, false)
}

// play is playOut. With checkLegal it also finds each move among the engine's
// legal actions and requires the turn's state and events to be exactly what
// the engine gives for that action. That costs too much to do in every test.
func play(tb reporter, state engine.State, checkLegal bool) []engine.State {
	tb.Helper()
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		seat, due := engine.ToAct(state)
		if !due {
			tb.Fatalf("no seat to act in phase %v", state.Phase())
		}
		turn, err := ai.TakeTurn(state)
		if err != nil {
			tb.Fatalf("TakeTurn in phase %v: %v", state.Phase(), err)
		}
		if turn.Fault != nil {
			tb.Fatalf("fault in phase %v: %v", state.Phase(), turn.Fault)
		}
		if checkLegal {
			legal := engine.LegalActions(state)
			index := slices.IndexFunc(legal, func(a engine.Action) bool {
				next, _, err := engine.Apply(state, seat, a)
				return err == nil && reflect.DeepEqual(next, turn.State)
			})
			if index < 0 {
				tb.Fatalf("move in phase %v by seat %d is not a legal action", state.Phase(), seat)
			}
			if _, events, _ := engine.Apply(state, seat, legal[index]); !reflect.DeepEqual(events, turn.Events) {
				tb.Fatalf("events in phase %v = %+v, want %+v", state.Phase(), turn.Events, events)
			}
		}
		state = turn.State
		states = append(states, state)
	}
	return states
}

// quietReckoners seats Reckoner with sampling turned off in every seat. Games
// played with it reach their positions cheaply; a test that needs sampling
// calls TakeTurn only at the positions it checks.
func quietReckoners() [engine.Seats]ai.Player {
	settings := reckoner.DefaultSettings()
	settings.SampleDeals = 0
	var players [engine.Seats]ai.Player
	for i := range players {
		players[i] = reckoner.New(settings)
	}
	return players
}

// playQuiet plays the game from its start to its finish with players that do
// not sample, and returns every state.
func playQuiet(tb reporter, seed engine.Seed, seats [engine.Seats]engine.Occupant) []engine.State {
	tb.Helper()
	return playPlayers(tb, start(tb, seed, seats), quietReckoners())
}

// playPlayers plays the game on with TakeTurnWith and returns every state
// from the given one to the end.
func playPlayers(tb reporter, state engine.State, players [engine.Seats]ai.Player) []engine.State {
	tb.Helper()
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		turn, err := ai.TakeTurnWith(state, players)
		if err != nil || turn.Fault != nil {
			tb.Fatalf("err %v, fault %v", err, turn.Fault)
		}
		state = turn.State
		states = append(states, state)
	}
	return states
}

// mixedPlayers gives each seat the player its label names, except that Reckoner
// does not sample. The returned occupants carry the same labels.
func mixedPlayers(tb reporter, labels []string) ([engine.Seats]engine.Occupant, [engine.Seats]ai.Player) {
	tb.Helper()
	var seats [engine.Seats]engine.Occupant
	players := quietReckoners()
	for i, label := range labels {
		seats[i] = engine.AI{Personality: label, Difficulty: ai.Strong}
		if label == ai.Reckoner {
			continue
		}
		p, ok := ai.PlayerOf(label)
		if !ok {
			tb.Fatalf("no player for %q", label)
		}
		players[i] = p
	}
	return seats, players
}

// isLegalMove reports whether the turn's state is what the engine gives for
// one of the legal actions of the state it was taken from.
func isLegalMove(state engine.State, turn ai.Turn) bool {
	seat, _ := engine.ToAct(state)
	return slices.ContainsFunc(engine.LegalActions(state), func(a engine.Action) bool {
		next, _, err := engine.Apply(state, seat, a)
		return err == nil && reflect.DeepEqual(next, turn.State)
	})
}

func TestWholeGamesAreCompleted(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		states := playQuiet(t, seedGen().Draw(t, "seed"), allDefault())
		fin, ok := states[len(states)-1].(engine.Finished)
		if !ok {
			t.Fatalf("last state is %T", states[len(states)-1])
		}
		if len(fin.Completed) != engine.Rounds {
			t.Fatalf("completed rounds = %d, want %d", len(fin.Completed), engine.Rounds)
		}
	})
}

// fixedSeeds are the games played by the tests whose checks cost too much to
// run over every generated game.
var fixedSeeds = [...]engine.Seed{{1}, {2}, {3}, {4}, {5}}

// TestDefaultPlayersPlayLegallyAndReplay plays whole games of four default
// players, which sample, and finds every move among the engine's legal
// actions. Each game is played twice and must replay identically. Only a few
// games are played because each costs seconds.
func TestDefaultPlayersPlayLegallyAndReplay(t *testing.T) {
	t.Parallel()
	for _, seed := range fixedSeeds[:2] {
		t.Run(fmt.Sprintf("seed %d", seed[0]), func(t *testing.T) {
			t.Parallel()
			a := play(t, start(t, seed, allDefault()), true)
			b := playOut(t, start(t, seed, allDefault()))
			if !reflect.DeepEqual(a, b) {
				t.Fatal("same seed and seating gave different games")
			}
			if _, ok := a[len(a)-1].(engine.Finished); !ok {
				t.Fatalf("last state is %T", a[len(a)-1])
			}
		})
	}
}

// TestStandInPlaysForALeaver checks that a human who leaves a started game
// is replaced by the default AI player, which then takes the seat's turns
// until the human takes the seat back.
func TestStandInPlaysForALeaver(t *testing.T) {
	t.Parallel()
	seats := allDefault()
	seats[0] = engine.Human{Player: 1, Joined: 1}
	seats[1] = engine.Human{Player: 2, Joined: 2}
	state := start(t, engine.Seed{6}, seats)

	seat, _ := engine.ToAct(state)
	for !isHuman(seats[seat]) {
		state = mustTakeTurn(t, state)
		seat, _ = engine.ToAct(state)
	}
	leaver := seats[seat].(engine.Human).Player

	state, _, err := engine.ApplyTable(state, leaver, engine.Leave{StandIn: ai.Default()})
	if err != nil {
		t.Fatalf("Leave: %v", err)
	}
	legal := engine.LegalActions(state)
	turn, err := ai.TakeTurn(state)
	if err != nil || turn.Fault != nil {
		t.Fatalf("stand-in's turn: err %v, fault %v", err, turn.Fault)
	}
	if !slices.ContainsFunc(legal, func(a engine.Action) bool {
		next, _, err := engine.Apply(state, seat, a)
		return err == nil && reflect.DeepEqual(next, turn.State)
	}) {
		t.Fatal("stand-in did not make a legal move for the leaver's seat")
	}

	state, _, err = engine.ApplyTable(turn.State, leaver, engine.TakeSeatBack{})
	if err != nil {
		t.Fatalf("TakeSeatBack: %v", err)
	}
	// Play on until the seat is to act again. The other human's moves are
	// made for them.
	for {
		toAct, _ := engine.ToAct(state)
		if toAct == seat {
			break
		}
		if isHuman(seats[toAct]) {
			if state, _, err = engine.Apply(state, toAct, engine.LegalActions(state)[0]); err != nil {
				t.Fatal(err)
			}
			continue
		}
		state = mustTakeTurn(t, state)
	}
	if _, err := ai.TakeTurn(state); !errors.Is(err, ai.ErrNotAITurn) {
		t.Fatalf("after the seat was taken back: err = %v, want ErrNotAITurn", err)
	}
}

func isHuman(o engine.Occupant) bool {
	_, ok := o.(engine.Human)
	return ok
}

func mustTakeTurn(t *testing.T, state engine.State) engine.State {
	t.Helper()
	turn, err := ai.TakeTurn(state)
	if err != nil {
		t.Fatalf("TakeTurn: %v", err)
	}
	return turn.State
}

func TestUnrecognisedLabelsStillPlay(t *testing.T) {
	t.Parallel()
	labels := []string{"", "nonsense", "RANDOM", "strong ", "Strong"}
	rapid.Check(t, func(t *rapid.T) {
		var seats [engine.Seats]engine.Occupant
		for i := range seats {
			seats[i] = engine.AI{
				Personality: rapid.SampledFrom(append([]string{ai.Random}, labels...)).Draw(t, "personality"),
				Difficulty:  rapid.SampledFrom(append([]string{ai.Strong}, labels...)).Draw(t, "difficulty"),
			}
		}
		// The positions are reached without sampling; the seats' labels are
		// still the ones under test at the position checked.
		states := playQuiet(t, seedGen().Draw(t, "seed"), seats)
		state := states[rapid.IntRange(0, len(states)-2).Draw(t, "step")]
		turn, err := ai.TakeTurn(state)
		if err != nil || turn.Fault != nil {
			t.Fatalf("err %v, fault %v", err, turn.Fault)
		}
		if !isLegalMove(state, turn) {
			t.Fatal("the move is not a legal action")
		}
	})
}

func TestTakeTurnTwiceAgrees(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		states := playQuiet(t, seedGen().Draw(t, "seed"), allDefault())
		state := states[rapid.IntRange(0, len(states)-2).Draw(t, "step")]
		first, err1 := ai.TakeTurn(state)
		second, err2 := ai.TakeTurn(state)
		if err1 != nil || err2 != nil {
			t.Fatalf("errors: %v, %v", err1, err2)
		}
		if !reflect.DeepEqual(first, second) {
			t.Fatal("two calls on the same state differ")
		}
	})
}

func TestTakeTurnDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		seed := seedGen().Draw(t, "seed")
		all := playQuiet(t, seed, allDefault())
		step := rapid.IntRange(0, len(all)-2).Draw(t, "step")
		// A second copy, built independently, shares no memory with the first.
		other := playQuiet(t, seed, allDefault())
		state, want := all[step], other[step]
		if _, err := ai.TakeTurn(state); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(state, want) {
			t.Fatal("TakeTurn changed the state it was given")
		}
	})
}

func humanSeated() [engine.Seats]engine.Occupant {
	seats := allDefault()
	seats[0] = engine.Human{Player: 1, Joined: 1}
	return seats
}

func TestHumanToActIsNotAITurn(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		state := start(t, seedGen().Draw(t, "seed"), humanSeated())
		for {
			seat, due := engine.ToAct(state)
			if !due {
				t.Fatal("game ended before the human acted")
			}
			if seat == 0 {
				break
			}
			turn, err := ai.TakeTurn(state)
			if err != nil {
				t.Fatalf("AI seat %d: %v", seat, err)
			}
			state = turn.State
		}
		if _, err := ai.TakeTurn(state); !errors.Is(err, ai.ErrNotAITurn) {
			t.Fatalf("err = %v, want ErrNotAITurn", err)
		}
	})
}

func TestPregameIsNotAITurn(t *testing.T) {
	t.Parallel()
	pregame, err := engine.NewPregame(engine.Seed{1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ai.TakeTurn(pregame); !errors.Is(err, ai.ErrNotAITurn) {
		t.Fatalf("err = %v, want ErrNotAITurn", err)
	}
}

func TestFinishedGameIsNotAITurn(t *testing.T) {
	t.Parallel()
	states := playQuiet(t, engine.Seed{3}, allDefault())
	if _, err := ai.TakeTurn(states[len(states)-1]); !errors.Is(err, ai.ErrNotAITurn) {
		t.Fatalf("err = %v, want ErrNotAITurn", err)
	}
}

func TestOffersRefusesUnknownLabels(t *testing.T) {
	t.Parallel()
	p, d := ai.Personalities()[0], ai.Difficulties()[0]
	for _, bad := range []string{"", "nonsense", " " + p, p + " "} {
		if ai.Offers(bad, d) {
			t.Errorf("Offers(%q, %q) = true", bad, d)
		}
	}
	for _, bad := range []string{"", "nonsense", " " + d, d + " "} {
		if ai.Offers(p, bad) {
			t.Errorf("Offers(%q, %q) = true", p, bad)
		}
	}
	if ai.Offers("", "") {
		t.Error(`Offers("", "") = true`)
	}
	// A difficulty is not a personality and the reverse.
	if ai.Offers(d, p) {
		t.Errorf("Offers(%q, %q) = true", d, p)
	}
}

func TestDefault(t *testing.T) {
	t.Parallel()
	d := ai.Default()
	if !ai.Offers(d.Personality, d.Difficulty) {
		t.Errorf("default %+v is not offered", d)
	}
	if d.Difficulty != ai.Strong {
		t.Errorf("default difficulty = %q, want strong", d.Difficulty)
	}
	if d.Original != (engine.Human{}) {
		t.Errorf("default has Original set: %+v", d.Original)
	}
}

func TestListsAreCopies(t *testing.T) {
	t.Parallel()
	for name, get := range map[string]func() []string{
		"Personalities": ai.Personalities,
		"Difficulties":  ai.Difficulties,
	} {
		want := slices.Clone(get())
		got := get()
		for i := range got {
			got[i] = "changed"
		}
		if !slices.Equal(get(), want) {
			t.Errorf("%s: changing the result changed the next call's", name)
		}
	}
}

func TestDifficultiesStrongestFirst(t *testing.T) {
	t.Parallel()
	if got := ai.Difficulties(); len(got) == 0 || got[0] != ai.Strong {
		t.Fatalf("Difficulties = %v, want strong first", got)
	}
}
