//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

var wantTooManyGames = wantRule(nommiev1.ErrorCode_ERROR_CODE_TOO_MANY_GAMES, "limit", "20")

// createGames has the person create n games.
func createGames(p *gamer, n int) {
	p.g.t.Helper()
	for range n {
		p.create("table")
	}
}

func TestCreatingAGameInTwentyLiveGamesIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	busy := g.person("Bea")
	createGames(busy, 20)

	_, err := gcall(busy, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: "one more"})
	refused(t, err, wantTooManyGames)

	// Somebody else is unaffected.
	g.person("Ola").create("table")
}

func TestTakingASeatInTwentyLiveGamesIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	busy, host := g.person("Bea"), g.person("Hal")
	createGames(busy, 20)

	t.Run("JoinGame", func(t *testing.T) {
		id, version := host.create("open")
		before := host.game(id)
		_, err := gcall(busy, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: version})
		refused(t, err, wantTooManyGames)
		host.unchanged(id, before)
	})
	t.Run("TakeAISeat", func(t *testing.T) {
		id, version := host.create("full of AI players")
		for range 3 {
			version = gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: version,
				Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG}).GetVersion()
		}
		before := host.game(id)
		_, err := gcall(busy, g.client.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: id, Version: version})
		refused(t, err, wantTooManyGames)
		host.unchanged(id, before)
	})
}

func TestARefusalInTwentyLiveGamesAnnouncesNothing(t *testing.T) {
	t.Parallel()
	g, notifier := newAnnouncedEnv(t)
	busy, host := g.person("Bea"), g.person("Hal")
	var own, ownVersions []int64
	for range 20 {
		id, version := busy.create("table")
		own, ownVersions = append(own, id), append(ownVersions, version)
	}
	open, openVersion := host.create("open")
	full, fullVersion := host.create("full of AI players")
	for range 3 {
		fullVersion = gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: full, Version: fullVersion,
			Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG}).GetVersion()
	}

	for i, c := range []struct {
		name string
		call func() error
	}{
		{"CreateGame", func() error {
			_, err := gcall(busy, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: "one more"})
			return err
		}},
		{"JoinGame", func() error {
			_, err := gcall(busy, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: open, Version: openVersion})
			return err
		}},
		{"TakeAISeat", func() error {
			_, err := gcall(busy, g.client.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: full, Version: fullVersion})
			return err
		}},
	} {
		notifier.take()
		refused(t, c.call(), wantTooManyGames)
		if got := notifier.take(); len(got) != 0 {
			t.Errorf("a refused %s announced %v", c.name, got)
		}

		// With a game fewer the same call is allowed, and is announced. It
		// leaves the person in twenty again.
		gok(busy, g.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: own[i], Version: ownVersions[i]})
		notifier.take()
		if err := c.call(); err != nil {
			t.Fatalf("%s in nineteen live games: %v", c.name, err)
		}
		if got := notifier.take(); len(got) != 1 {
			t.Errorf("an allowed %s announced %v, want one game", c.name, got)
		}
	}
}

func TestTakingASeatBackIsNotRefusedInTwentyLiveGames(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	busy := tb.seats[1]
	gok(busy, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: busy.current(tb.id)})
	// The seat left in the started game is still one of the twenty.
	createGames(busy, 19)
	_, err := gcall(busy, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: "one more"})
	refused(t, err, wantTooManyGames)

	version := busy.current(tb.id)
	res := gok(busy, g.client.TakeSeatBack, &nommiev1.TakeSeatBackRequest{GameId: tb.id, Version: version})
	if res.GetVersion() != version+1 {
		t.Errorf("taking the seat back answered version %d, want %d", res.GetVersion(), version+1)
	}
}
