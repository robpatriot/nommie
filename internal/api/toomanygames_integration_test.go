//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

var wantTooManyGames = wantRule(nommiev1.ErrorCode_ERROR_CODE_TOO_MANY_GAMES, "limit", "20")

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
