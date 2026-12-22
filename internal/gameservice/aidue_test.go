//go:build integration

package gameservice_test

import (
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// aiDueIn says, from a view alone, whether the move due is an AI player's:
// someone is to act and the seat they act from holds an AI. It is worked out
// from the public table, not from the code under test.
func aiDueIn(t *testing.T, v engine.View) bool {
	t.Helper()
	seat, ok := toAct(v)
	if !ok {
		return false
	}
	_, isAI := seatsOf(t, v)[seat].(engine.AI)
	return isAI
}

// requireAIDue requires the change and a fresh view of the game both to say
// that an AI is due exactly when the seat to act holds one.
func (e *env) requireAIDue(id storage.GameID, viewer engine.PlayerID, c gameservice.Change, what string) {
	e.t.Helper()
	e.requireAIDueIn(c, e.view(id, viewer), what)
}

// requireAIDueIn is requireAIDue with the fresh view already read.
func (e *env) requireAIDueIn(c gameservice.Change, v gameservice.Viewed, what string) {
	e.t.Helper()
	want := aiDueIn(e.t, v.View)
	if c.AIDue != want {
		e.t.Errorf("%s: the change has AIDue %v, want %v (the view is a %T)", what, c.AIDue, want, v.View)
	}
	if v.AIDue != want {
		e.t.Errorf("%s: the view has AIDue %v, want %v (the view is a %T)", what, v.AIDue, want, v.View)
	}
}

// aiDueStart makes an unstarted game of the given number of humans with AI
// players in the other seats, readies everyone, starts it and returns the
// start's change.
func (e *env) aiDueStart(humans int) (storage.GameID, []engine.PlayerID, gameservice.Change) {
	e.t.Helper()
	id, host := e.pregame()
	users := []engine.PlayerID{host}
	for len(users) < humans {
		u := e.user()
		e.table(id, u, engine.Join{})
		users = append(users, u)
	}
	for range engine.Seats - humans {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	for _, u := range users {
		e.table(id, u, engine.SetReady{Ready: true})
	}
	return id, users, e.table(id, host, engine.StartGame{})
}

// aiDuePlay makes the moves of whoever is to act until done holds of the view
// the first person has: the humans move from what their own views offer, and
// AIMove makes the AI players'.
func (e *env) aiDuePlay(id storage.GameID, users []engine.PlayerID, done func(engine.View) bool) {
	e.t.Helper()
	v := e.view(id, users[0])
	for range 5000 {
		if done(v.View) {
			return
		}
		_, v = e.step(id, users[0], v)
	}
	e.t.Fatal("the wanted situation did not arise in 5000 moves")
}

func isFinished(v engine.View) bool { _, ok := v.(engine.FinishedView); return ok }

// An unstarted game never has an AI due, whoever is seated in it.
func TestAIDueIsFalseInAPregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	if e.view(id, host).AIDue {
		t.Fatal("a new game has AIDue")
	}
	for range 3 {
		c := e.table(id, host, engine.AddAI{AI: ai.Default()})
		if c.AIDue {
			t.Fatalf("adding an AI to an unstarted game gave AIDue")
		}
		if v := e.view(id, host); v.AIDue {
			t.Fatalf("an unstarted game with AI players has AIDue")
		}
	}
	c := e.table(id, host, engine.SetReady{Ready: true})
	if c.AIDue {
		t.Fatalf("a ready change in the pregame gave AIDue")
	}
}

func TestAIDueIsFalseWhenAGameIsDeleted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	c, err := e.svc.Delete(t.Context(), id, host, e.view(id, host).Version, time.Now())
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !c.Deleted || c.AIDue {
		t.Fatalf("deleting an unstarted game gave %+v, want Deleted and no AIDue", c)
	}
}

// A start leaves an AI due exactly when an AI sits in the seat that is first
// to bid. The deal is drawn at random, so games are started until both
// outcomes have been seen.
func TestAStartSetsAIDueExactlyWhenAnAIBidsFirst(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var sawAI, sawHuman bool
	for range 80 {
		id, users, c := e.aiDueStart(1)
		e.requireAIDue(id, users[0], c, "a start")
		if c.AIDue {
			sawAI = true
		} else {
			sawHuman = true
		}
		if sawAI && sawHuman {
			return
		}
	}
	t.Fatalf("in 80 starts an AI bid first: %v; a human bid first: %v", sawAI, sawHuman)
}

// Through a game of one person against three AI players, played until it has
// passed from the first round into the next and shown every kind of hand-over
// between person and AI, then from the start of the last round to the finish,
// every change and every view agrees with the seat to act, and the finished
// game has none. The rounds skipped repeat what these hold.
func TestAIDueFollowsTheSeatToActThroughAGame(t *testing.T) {
	t.Parallel()
	e := newEnvWith(t, firstAllowed{})
	id, users, c := e.aiDueStart(1)
	human := users[0]
	e.requireAIDue(id, human, c, "the start")

	var humanThenAI, humanThenHuman, aiThenAI, aiThenHuman int
	play := func(done func(engine.View) bool) {
		t.Helper()
		v := e.view(id, human)
		for range 2000 {
			if done(v.View) {
				return
			}
			seat, _ := toAct(v.View)
			mine, _ := viewerOf(v.View).Seat()
			humanMoved := mine == seat
			c, after := e.step(id, human, v)
			e.requireAIDueIn(c, after, "a move")
			switch {
			case humanMoved && c.AIDue:
				humanThenAI++
			case humanMoved && !isFinished(after.View):
				humanThenHuman++
			case !humanMoved && c.AIDue:
				aiThenAI++
			case !humanMoved && !isFinished(after.View):
				aiThenHuman++
			}
			v = after
		}
		t.Fatal("the wanted point was not reached in 2000 moves")
	}
	// Every seat bids its first allowed bid, so the highest bids in each of the
	// first four rounds are equal, and equal bids go to the earliest bidder,
	// the seat left of the dealer, who chooses trump and leads. The dealer
	// moves one seat each round, so the person sits left of the dealer in one
	// of the first four rounds, and that round holds every case. The play
	// stops after four rounds at the latest, and any case not seen by then is
	// reported before the last round can supply it.
	play(func(v engine.View) bool {
		return roundsCompleted(v) >= 4 || (roundsCompleted(v) >= 1 && humanThenAI > 0 && humanThenHuman > 0 && aiThenAI > 0 && aiThenHuman > 0)
	})
	for name, n := range map[string]int{
		"a human move that left an AI next":   humanThenAI,
		"a human move that left a human next": humanThenHuman,
		"an AI move that left an AI next":     aiThenAI,
		"an AI move that left a human next":   aiThenHuman,
	} {
		if n == 0 {
			t.Errorf("the first four rounds held no case of %s", name)
		}
	}

	id = e.copyOf(id, engine.Rounds)
	play(isFinished)
	if v := e.view(id, human); v.AIDue {
		t.Error("a finished game has AIDue")
	}
}

// A person leaving a started game puts an AI in their seat. The move due then
// is an AI's if the leaver's seat was to act, or if an AI was already to act;
// it is a human's if another human was to act.
func TestAIDueAfterALeaveFromAStartedGame(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// when says, of the leaver's own view, that it is the time to leave.
		when func(t *testing.T, v engine.View) bool
	}{
		{"at the leaver's turn", func(_ *testing.T, v engine.View) bool {
			seat, ok := toAct(v)
			mine, seated := viewerOf(v).Seat()
			return ok && seated && seat == mine
		}},
		{"at an AI's turn", func(t *testing.T, v engine.View) bool { return aiDueIn(t, v) }},
		{"at the other human's turn", func(t *testing.T, v engine.View) bool {
			seat, ok := toAct(v)
			if !ok {
				return false
			}
			mine, _ := viewerOf(v).Seat()
			_, isHuman := seatsOf(t, v)[seat].(engine.Human)
			return isHuman && seat != mine
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			id, users, _ := e.aiDueStart(2)
			leaver, other := users[0], users[1]
			e.aiDuePlay(id, users, func(v engine.View) bool { return tc.when(t, v) })

			before := e.view(id, leaver)
			// Who is to act is the same after the leave as before it: only
			// who sits in the leaver's seat changes.
			seat, _ := toAct(before.View)
			leaverSeat, _ := viewerOf(before.View).Seat()
			want := aiDueIn(t, before.View) || seat == leaverSeat
			c := e.table(id, leaver, engine.Leave{})
			if c.AIDue != want {
				t.Errorf("the leave has AIDue %v, want %v", c.AIDue, want)
			}
			e.requireAIDue(id, other, c, "after the leave")
			if v := e.view(id, other); v.AIDue != want {
				t.Errorf("the view has AIDue %v, want %v", v.AIDue, want)
			}
		})
	}
}

// The last human leaving a started game ends it: nothing is then due.
func TestAIDueIsFalseOnAnAbandonedGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users, _ := e.aiDueStart(1)
	c := e.table(id, users[0], engine.Leave{})
	if _, ok := e.view(id, users[0]).View.(engine.AbandonedView); !ok {
		t.Fatalf("the game is a %T after its last human left, want it abandoned", e.view(id, users[0]).View)
	}
	if c.AIDue {
		t.Error("an abandoned game's change has AIDue")
	}
	if e.view(id, users[0]).AIDue {
		t.Error("an abandoned game's view has AIDue")
	}
}

// ---- the start-up list ----

func TestStartedWithAIListsStartedGamesWithAnAISeatAndNoOthers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// Listed: games in progress with an AI in a seat.
	oneHuman, _, _ := e.aiDueStart(1)
	twoHumans, _, _ := e.aiDueStart(2)
	playingID, playingUsers, _ := e.aiDueStart(1)
	e.aiDuePlay(playingID, playingUsers, func(v engine.View) bool { return v.Phase() == engine.PhasePlaying })
	// All four seats were people, and one left: an AI plays the seat.
	standIn, standInUsers, _ := e.aiDueStart(4)
	e.table(standIn, standInUsers[3], engine.Leave{})

	// Not listed.
	pregame, host := e.pregame()
	e.table(pregame, host, engine.AddAI{AI: ai.Default()})
	e.aiDueStart(4)
	abandoned, abandonedUsers, _ := e.aiDueStart(1)
	e.table(abandoned, abandonedUsers[0], engine.Leave{})
	e.copyWith(0, e.user())

	got, err := e.svc.StartedWithAI(t.Context())
	if err != nil {
		t.Fatalf("StartedWithAI: %v", err)
	}
	want := []storage.GameID{oneHuman, twoHumans, playingID, standIn}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("StartedWithAI listed %v, want %v", got, want)
	}
}

func TestStartedWithAIIsEmptyWhenNoGameHasAnAI(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pregame()
	e.aiDueStart(4)
	got, err := e.svc.StartedWithAI(t.Context())
	if err != nil {
		t.Fatalf("StartedWithAI: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("StartedWithAI listed %v, want none", got)
	}
}
