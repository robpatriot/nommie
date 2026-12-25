//go:build integration

package api_test

import "testing"

// The lobby's totals arrive in their own fields: the games to join, the games
// to watch and the free seats across the games to join. The caller's own game
// counts in none.
func TestTheLobbyCarriesItsTotals(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)

	first, _ := e.person("Hana").create("first")
	second, _ := e.person("Ines").create("second")

	people := []*gamer{e.person("Ann"), e.person("Ben"), e.person("Cat"), e.person("Don")}
	started, _ := people[0].create("in progress")
	for _, p := range people[1:] {
		join(p, started)
	}
	readyAll(started, people)
	startPregame(started, people)

	caller := e.person("Gus")
	own, _ := caller.create("own")

	lists := e.watchLobby(caller, "").requireLobby(games(own), games(second, first), games(started))
	if got := lists.GetGamesToJoinTotal(); got != 2 {
		t.Errorf("games_to_join_total is %d, want 2", got)
	}
	if got := lists.GetGamesToWatchTotal(); got != 1 {
		t.Errorf("games_to_watch_total is %d, want 1", got)
	}
	if got := lists.GetFreeSeatsTotal(); got != 6 {
		t.Errorf("free_seats_total is %d, want 6", got)
	}
}
