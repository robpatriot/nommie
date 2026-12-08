package engine_test

import (
	"reflect"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// The last trick of a round, per docs/live-updates.md "A round's last trick":
// nil until a round has been completed; then the final trick of the round
// completed most recently, in every later phase until the next round
// completes; present in the finished game; absent from an abandoned one.
//
// The expected trick is worked out here from the cards played and the rules of
// play in docs/game-rules.md, never from the engine's own Tricks.

// gameOf returns the Game a started state carries.
func gameOf(state engine.State) (engine.Game, bool) {
	switch s := state.(type) {
	case engine.Bidding:
		return s.Game, true
	case engine.TrumpSelection:
		return s.Game, true
	case engine.Playing:
		return s.Game, true
	case engine.Finished:
		return s.Game, true
	case engine.Pregame, engine.Abandoned:
	}
	return engine.Game{}, false
}

// lastTrickOfView returns the last trick a view of a started game carries.
func lastTrickOfView(view engine.View) (*engine.Trick, bool) {
	switch v := view.(type) {
	case engine.BiddingView:
		return v.LastTrick, true
	case engine.TrumpSelectionView:
		return v.LastTrick, true
	case engine.PlayingView:
		return v.LastTrick, true
	case engine.FinishedView:
		return v.LastTrick, true
	case engine.PregameView, engine.AbandonedView:
	}
	return nil, false
}

// sameTrick requires got to hold the same trick as want, or neither to hold
// one.
func sameTrick(t *rapid.T, what string, got, want *engine.Trick) {
	t.Helper()
	switch {
	case got == nil && want == nil:
	case got == nil || want == nil:
		t.Fatalf("%s: last trick %v, want %v", what, got, want)
	case *got != *want:
		t.Fatalf("%s: last trick %+v, want %+v", what, *got, *want)
	}
}

// expectedLastTricks replays the record of a game against the rules and
// returns, for each move, the last trick that the state after it must hold.
// The first entry, at index 0, is for the state before the first move.
func expectedLastTricks(t *rapid.T, g game) []*engine.Trick {
	t.Helper()
	out := make([]*engine.Trick, 0, len(g.moves)+1)
	var current *engine.Trick
	out = append(out, current)

	dealer := g.start.Dealer
	round := 0
	var (
		trump      engine.Trump
		leader     engine.Seat
		plays      [engine.Seats]engine.Card // by seat
		order      [engine.Seats]engine.Card // in the order played
		played     int
		tricksDone int
	)
	leader = seatAt(dealer, 1)
	for _, m := range g.moves {
		hs := specHandSizes[round]
		switch a := m.action.(type) {
		case engine.Bid:
		case engine.ChooseTrump:
			trump = a.Trump
		case engine.PlayCard:
			plays[m.seat] = a.Card
			order[played] = a.Card
			played++
			if played == engine.Seats {
				suit, has := specTrumpSuit(trump)
				winner := seatAt(leader, specTrickWinner(order, suit, has))
				tricksDone++
				if tricksDone == hs {
					current = &engine.Trick{Leader: leader, Cards: plays, Winner: winner}
					// The round is over: the next begins.
					round++
					dealer = dealer.Next()
					leader = seatAt(dealer, 1)
					tricksDone = 0
				} else {
					leader = winner
				}
				played = 0
				plays = [engine.Seats]engine.Card{}
			}
		}
		out = append(out, current)
	}
	return out
}

// TestLastTrickThroughWholeGames checks the state and every viewer's view
// after each move of random whole games.
func TestLastTrickThroughWholeGames(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		g := playGame(t, nil)
		want := expectedLastTricks(t, g)

		if got, _ := gameOf(g.start); got.LastTrick != nil {
			t.Fatalf("a game at its start has the last trick %+v", *got.LastTrick)
		}
		viewers := []engine.Viewer{engine.Spectator()}
		for s := range engine.Seats {
			viewers = append(viewers, engine.SeatViewer(engine.Seat(s)))
		}

		rounds := 0
		for i, m := range g.moves {
			game, ok := gameOf(m.after)
			if !ok {
				t.Fatalf("move %d: no game in %T", i, m.after)
			}
			sameTrick(t, "state after move "+itoa(i), game.LastTrick, want[i+1])
			if want[i+1] != want[i] {
				rounds++
			}

			// Views: the spectator's after every move, and everyone's where
			// the last trick has just changed, at the next move, and at
			// intervals.
			changed := want[i+1] != want[i]
			shown := viewers[:1]
			if changed || i%7 == 0 || (i > 0 && want[i] != want[i-1]) {
				shown = viewers
			}
			for _, v := range shown {
				view := engine.ViewFor(m.after, v)
				got, ok := lastTrickOfView(view)
				if !ok {
					t.Fatalf("move %d: a started game has the view %T", i, view)
				}
				sameTrick(t, "view after move "+itoa(i), got, want[i+1])
				if got != nil && game.LastTrick != nil && got == game.LastTrick {
					t.Fatalf("move %d: the view holds the state's own trick, not a copy", i)
				}
			}
		}
		if rounds != engine.Rounds {
			t.Fatalf("the last trick changed %d times, want once for each of %d rounds", rounds, engine.Rounds)
		}

		// The finished game and its view hold the last trick of round 26.
		fin, ok := g.final.(engine.Finished)
		if !ok {
			t.Fatalf("the game ended in %T", g.final)
		}
		last := want[len(want)-1]
		if last == nil {
			t.Fatal("no round was completed in a whole game")
		}
		sameTrick(t, "the finished state", fin.LastTrick, last)
		for _, v := range viewers {
			view, ok := engine.ViewFor(g.final, v).(engine.FinishedView)
			if !ok {
				t.Fatalf("the view of a finished game is %T", engine.ViewFor(g.final, v))
			}
			sameTrick(t, "the finished view", view.LastTrick, last)
		}

		// Earlier states were never changed by later moves.
		for i, m := range g.moves {
			game, _ := gameOf(m.after)
			sameTrick(t, "state after move "+itoa(i)+", looked at again", game.LastTrick, want[i+1])
		}
	})
}

func itoa(i int) string { return strconv.Itoa(i) }

// A game that ends because its last human left has no last trick to show: its
// view holds nothing of the play, though the state under it had a trick.
func TestAnAbandonedViewHoldsNoLastTrick(t *testing.T) {
	t.Parallel()
	var seed engine.Seed
	seed[0] = 9
	seats := [engine.Seats]engine.Occupant{
		engine.Human{Player: 1, Joined: 1},
		engine.Human{Player: 2, Joined: 2},
		engine.Human{Player: 3, Joined: 3},
		engine.Human{Player: 4, Joined: 4},
	}
	start, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		t.Fatal(err)
	}
	var state engine.State = start
	// Play the first round out, taking the first move offered each time.
	for {
		if game, _ := gameOf(state); game.LastTrick != nil {
			break
		}
		seat, ok := engine.ToAct(state)
		legal := engine.LegalActions(state)
		if !ok || len(legal) == 0 {
			t.Fatalf("no move is due in %T before a round was completed", state)
		}
		state, _, err = engine.Apply(state, seat, legal[0])
		if err != nil {
			t.Fatalf("a legal move was refused: %v", err)
		}
	}
	for player := engine.PlayerID(1); player <= 4; player++ {
		state, _, err = engine.ApplyTable(state, player, engine.Leave{StandIn: engine.AI{}})
		if err != nil {
			t.Fatalf("player %d leaving: %v", player, err)
		}
	}
	if _, ok := state.(engine.Abandoned); !ok {
		t.Fatalf("after every human left the game is %T, want abandoned", state)
	}
	for _, v := range []engine.Viewer{engine.Spectator(), engine.SeatViewer(0)} {
		view, ok := engine.ViewFor(state, v).(engine.AbandonedView)
		if !ok {
			t.Fatalf("the view of an abandoned game is %T", engine.ViewFor(state, v))
		}
		if _, has := reflect.TypeOf(view).FieldByName("LastTrick"); has {
			t.Error("the view of an abandoned game has a LastTrick")
		}
		if _, has := reflect.TypeOf(view).FieldByName("GameView"); has {
			t.Error("the view of an abandoned game holds the game's progress")
		}
	}
}
