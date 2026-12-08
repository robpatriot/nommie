package engine_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// A list of games asks JoinOptionFor of a game's seats alone. Its answer is
// the one the game gives: in the view of someone with no seat, and in
// whether their Join and TakeAISeat succeed.
func TestJoinOptionForAnswersAsTheGameDoes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var seats [engine.Seats]engine.Occupant
		var host engine.PlayerID
		joined := 0
		for seat := range seats {
			switch rapid.IntRange(0, 2).Draw(t, "occupant") {
			case 1:
				joined++
				player := engine.PlayerID(10 + seat)
				seats[seat] = engine.Human{Player: player, Joined: joined}
				if host == 0 {
					host = player
				}
			case 2:
				seats[seat] = engine.AI{Personality: "random", Difficulty: "strong"}
			}
		}
		pregame := engine.Pregame{Host: host, Seats: seats}
		const outsider = engine.PlayerID(99)

		option := engine.JoinOptionFor(seats)
		view, ok := engine.ViewFor(pregame, engine.ViewerFor(pregame, outsider)).(engine.PregameView)
		if !ok {
			t.Fatal("an unstarted game's view is not a PregameView")
		}
		if view.Join != option {
			t.Fatalf("JoinOptionFor says %v, the view of someone with no seat says %v", option, view.Join)
		}
		_, _, joinErr := engine.ApplyTable(pregame, outsider, engine.Join{})
		if (joinErr == nil) != (option == engine.JoinFreeSeat) {
			t.Fatalf("JoinOptionFor says %v, and Join gives %v", option, joinErr)
		}
		_, _, takeErr := engine.ApplyTable(pregame, outsider, engine.TakeAISeat{})
		if (takeErr == nil) != (option == engine.JoinAISeat) {
			t.Fatalf("JoinOptionFor says %v, and TakeAISeat gives %v", option, takeErr)
		}
	})
}

// ViewerAt answers, from a game's seats alone, as ViewerFor does for the
// game: for those playing a seat, those who left one, and anyone else.
func TestViewerAtAnswersAsViewerForDoes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var seats [engine.Seats]engine.Occupant
		joined := 0
		for seat := range seats {
			player := engine.PlayerID(10 + seat)
			switch rapid.IntRange(0, 2).Draw(t, "occupant") {
			case 1:
				joined++
				seats[seat] = engine.Human{Player: player, Joined: joined}
			case 2:
				// An AI playing for the seat's human, who left it.
				joined++
				seats[seat] = engine.AI{Personality: "random", Difficulty: "strong",
					Original: engine.Human{Player: player, Joined: joined}}
			}
		}
		state := engine.Abandoned{Game: engine.Game{Seats: seats}}
		for player := engine.PlayerID(9); player <= 14; player++ {
			if got, want := engine.ViewerAt(seats, player), engine.ViewerFor(state, player); got != want {
				t.Fatalf("player %d: ViewerAt gives %+v, ViewerFor %+v", player, got, want)
			}
		}
	})
}
