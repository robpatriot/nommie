//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// leave_deletes_game is true for the last human at the table, however many AI
// players are seated, and false for one of several humans or for a visitor.
func TestPregameSnapshotSaysWhetherLeavingDeletesTheGame(t *testing.T) {
	g := newGameEnv(t)
	host := g.person("Host")
	visitor := g.person("Visitor")
	id, _ := host.create("table")

	flag := func(p *gamer) bool {
		t.Helper()
		pre := p.game(id).GetPregame()
		if pre == nil {
			t.Fatalf("%s: the snapshot is not of a pregame", p.name)
		}
		return pre.GetLeaveDeletesGame()
	}

	if !flag(host) {
		t.Error("host alone: leave_deletes_game false, want true")
	}
	if flag(visitor) {
		t.Error("visitor: leave_deletes_game true, want false")
	}

	for range 2 {
		gok(host, g.client.AddAI, &nommiev1.AddAIRequest{
			GameId: id, Version: host.current(id),
			Personality: nommiev1.AiPersonality_AI_PERSONALITY_RANDOM,
			Difficulty:  nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM,
		})
	}
	if !flag(host) {
		t.Error("host among AI players: leave_deletes_game false, want true")
	}
	if flag(visitor) {
		t.Error("visitor at a table of one human: leave_deletes_game true, want false")
	}

	gok(visitor, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: visitor.current(id)})
	if flag(host) {
		t.Error("host with another human: leave_deletes_game true, want false")
	}
	if flag(visitor) {
		t.Error("second human: leave_deletes_game true, want false")
	}

	outsider := g.person("Outsider")
	if flag(outsider) {
		t.Error("outsider at a table of two humans: leave_deletes_game true, want false")
	}
}
