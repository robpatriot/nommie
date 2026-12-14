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
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

func requireLobby(t *testing.T, what string, c gameservice.Change, want bool) {
	t.Helper()
	if c.Lobby != want {
		t.Errorf("%s: the change's lobby mark is %v, want %v", what, c.Lobby, want)
	}
}

// Every change to who sits at an unstarted table is marked for the lobby,
// and a ready mark, which the lobby does not show, is not.
func TestTheLobbyMarkOfChangesToAnUnstartedTable(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest, other := e.user(), e.user()

	requireLobby(t, "a join", e.table(id, guest, engine.Join{}), true)
	requireLobby(t, "a ready mark", e.table(id, guest, engine.SetReady{Ready: true}), false)
	requireLobby(t, "a ready mark withdrawn", e.table(id, guest, engine.SetReady{Ready: false}), false)
	requireLobby(t, "adding an AI", e.table(id, host, engine.AddAI{AI: ai.Default()}), true)
	requireLobby(t, "changing an AI", e.table(id, host, engine.ChangeAI{Seat: 2, AI: engine.AI{Personality: ai.Random, Difficulty: ai.Weak}}), true)
	requireLobby(t, "adding a second AI", e.table(id, host, engine.AddAI{AI: ai.Default()}), true)
	requireLobby(t, "taking an AI's seat", e.table(id, other, engine.TakeAISeat{}), true)
	requireLobby(t, "removing a player", e.table(id, host, engine.RemovePlayer{Player: other}), true)
	requireLobby(t, "removing an AI", e.table(id, host, engine.RemoveAI{Seat: 3}), true)
	requireLobby(t, "a guest leaving", e.table(id, guest, engine.Leave{}), true)

	// The host leaving last deletes the game.
	version := e.view(id, host).Version
	c, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.Leave{}, time.Now())
	if err != nil {
		t.Fatalf("the last human leaving: %v", err)
	}
	if !c.Deleted {
		t.Fatal("the last human leaving did not delete the unstarted game")
	}
	requireLobby(t, "the last human leaving", c, true)
}

// A change that changes nothing is not marked: nothing is announced for it.
func TestAChangeThatChangesNothingIsNotMarkedForTheLobby(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, host, engine.SetReady{Ready: true})
	version := e.view(id, host).Version
	c, err := e.svc.ChangeTable(t.Context(), id, host, version, engine.SetReady{Ready: true}, time.Now())
	if err != nil {
		t.Fatalf("marking ready again: %v", err)
	}
	if len(c.Events) != 0 {
		t.Fatalf("marking ready again changed the game: %v", c.Events)
	}
	requireLobby(t, "marking ready again", c, false)
}

// Through the first round, the move into the second, and the last round to
// the finish, a bid, a choice of trump or a card is marked for the lobby only
// when it finishes the game, whether a human or an AI made it. The start is
// marked. The rounds between repeat what these hold.
func TestOnlyTheMoveThatFinishesAGameIsMarkedForTheLobby(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users, start := e.aiDueStart(2)
	requireLobby(t, "the start", start, true)

	marked := 0
	play := func(done func(engine.View) bool) {
		t.Helper()
		v := e.view(id, users[0])
		for range 500 {
			if done(v.View) {
				return
			}
			var c gameservice.Change
			c, v = e.step(id, users[0], v)
			finished := isFinished(v.View)
			if c.Lobby != finished {
				t.Fatalf("a move with the lobby mark %v left the game finished %v", c.Lobby, finished)
			}
			if c.Lobby {
				marked++
			}
		}
		t.Fatal("the wanted point was not reached in 500 moves")
	}
	play(func(v engine.View) bool { return roundsCompleted(v) == 1 })
	e.advanceStored(id, storagetest.RoundBegun(engine.Rounds))
	play(isFinished)

	if marked != 1 {
		t.Fatalf("%d moves were marked for the lobby, want only the last", marked)
	}
}

// Leaving a started game, taking the seat back, abandoning it and deleting
// it are each marked for the lobby.
func TestTheLobbyMarkOfChangesToAStartedGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users, _ := e.aiDueStart(2)
	host, guest := users[0], users[1]

	requireLobby(t, "a leave", e.table(id, guest, engine.Leave{}), true)
	requireLobby(t, "taking the seat back", e.table(id, guest, engine.TakeSeatBack{}), true)

	version := e.view(id, host).Version
	c, err := e.svc.Delete(t.Context(), id, host, version, time.Now())
	if err != nil {
		t.Fatalf("deleting the game: %v", err)
	}
	requireLobby(t, "a delete", c, true)

	other, others, _ := e.aiDueStart(1)
	requireLobby(t, "the last human leaving a started game", e.table(other, others[0], engine.Leave{}), true)
	if _, ok := e.view(other, others[0]).View.(engine.AbandonedView); !ok {
		t.Fatal("the last human leaving did not abandon the game")
	}
}

// The lobby's read lists every game not yet started and every game in
// progress, newest first, with its table and the names on it, and no game
// that is over.
func TestLobbyGamesListsTheGamesNotOver(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	unstarted, host := e.pregame()
	guest := e.user()
	e.table(unstarted, guest, engine.Join{})
	e.table(unstarted, host, engine.AddAI{AI: ai.Default()})

	playing, players, _ := e.aiDueStart(2)
	// A seat whose human left is played by an AI for them, and still names
	// them.
	e.table(playing, players[1], engine.Leave{})

	abandoned, alone, _ := e.aiDueStart(1)
	e.table(abandoned, alone[0], engine.Leave{})

	finished, _, _ := e.aiDueStart(1)
	e.advanceStored(finished, storagetest.Finished)

	games, err := e.svc.LobbyGames(t.Context())
	if err != nil {
		t.Fatalf("reading the lobby's games: %v", err)
	}
	ids := make([]storage.GameID, len(games))
	for i, g := range games {
		ids[i] = g.ID
	}
	if want := []storage.GameID{playing, unstarted}; !slices.Equal(ids, want) {
		t.Fatalf("the lobby lists games %v, want %v, newest first", ids, want)
	}

	// Each game is compared with what its own view shows.
	for _, g := range games {
		v := e.view(g.ID, host)
		if g.Name != v.Name {
			t.Errorf("game %d is listed as %q, want %q", g.ID, g.Name, v.Name)
		}
		_, notStarted := v.View.(engine.PregameView)
		if g.Started == notStarted {
			t.Errorf("game %d is listed with started %v, but its view is a %T", g.ID, g.Started, v.View)
		}
		if wantHost := hostOf(t, v.View); g.Host != wantHost {
			t.Errorf("game %d is listed with host %d, want %d", g.ID, g.Host, wantHost)
		}
		// The lobby does not read an AI seat's version.
		if seats := withoutVersions(seatsOf(t, v.View)); g.Seats != seats {
			t.Errorf("game %d is listed with seats %+v, want %+v", g.ID, g.Seats, seats)
		}
		for player, name := range v.Names {
			if g.Names[player] != name {
				t.Errorf("game %d names player %d %q, want %q", g.ID, player, g.Names[player], name)
			}
		}
		if len(g.Names) != len(v.Names) {
			t.Errorf("game %d names %v, want %v", g.ID, g.Names, v.Names)
		}
	}
}

// hostOf returns the host a view of a game in the lobby shows.
func hostOf(t *testing.T, v engine.View) engine.PlayerID {
	t.Helper()
	switch v := v.(type) {
	case engine.PregameView:
		return v.Host
	case engine.BiddingView:
		return v.Host
	case engine.TrumpSelectionView:
		return v.Host
	case engine.PlayingView:
		return v.Host
	case engine.FinishedView, engine.AbandonedView:
	}
	t.Fatalf("a game in the lobby has a %T", v)
	return 0
}
