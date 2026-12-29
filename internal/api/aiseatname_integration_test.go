//go:build integration

package api_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// aiDisplayNames returns the display name of the AI in each seat, "" for a
// seat that holds no AI.
func aiDisplayNames(seats []*nommiev1.Occupant) []string {
	names := make([]string, len(seats))
	for i, o := range seats {
		if a := o.GetAi(); a != nil {
			names[i] = a.GetDisplayName()
		}
	}
	return names
}

// requirePoolNames requires every AI among the seats to carry a display name
// from the pool, no two the same, and returns the names by seat.
func requirePoolNames(t *testing.T, where string, seats []*nommiev1.Occupant) []string {
	t.Helper()
	names := aiDisplayNames(seats)
	var seen []string
	for i, name := range names {
		if seats[i].GetAi() == nil {
			continue
		}
		if !slices.Contains(ai.Names(), name) {
			t.Errorf("%s: the AI in seat %d has the display name %q, which is not in the pool", where, i+1, name)
		}
		for _, other := range seen {
			if strings.EqualFold(other, name) {
				t.Errorf("%s: two AI seats are named %q", where, name)
			}
		}
		seen = append(seen, name)
	}
	return names
}

func requireSameNames(t *testing.T, where string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: the AI seats are named %q, want %q", where, got, want)
	}
}

// Criterion 13: a stand-in carries a display name from the pool, and the
// personality's name still, in the snapshot and in the lobby's list.
func TestAStandInCarriesItsDisplayName(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	tb := e.startedTable("Ann", "Ben", "Cat", "Don")
	ann, cat := tb.seats[0], tb.seats[2]
	gok(cat, e.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: cat.current(tb.id)})

	seats := occupants(ann.game(tb.id))
	names := requirePoolNames(t, "snapshot", seats)
	standIn := seats[2].GetAi()
	if standIn == nil {
		t.Fatal("seat 3 holds no AI after its person left")
	}
	if standIn.GetDisplayName() == "" || standIn.GetName() == "" {
		t.Errorf("the stand-in is %v, want a display name and the personality's name", standIn)
	}
	for i, name := range names {
		if i != 2 && name != "" {
			t.Errorf("seat %d, held by a person, shows the AI name %q", i+1, name)
		}
	}

	lobby := e.watchLobby(ann, "")
	lists := lobby.requireLobby(games(tb.id), nil, nil)
	requireSameNames(t, "lobby", aiDisplayNames(lists.GetMyGames()[0].GetSeats()), names)
	if got := lists.GetMyGames()[0].GetSeats()[2].GetAi().GetName(); got != standIn.GetName() {
		t.Errorf("lobby: the stand-in's personality name is %q, want %q", got, standIn.GetName())
	}
}

// An AI seat shows its label, its personality's name and its own display name
// in a snapshot, in the lobby and in the list of finished games. Only a
// snapshot shows its version.
func TestAnAISeatIsShownAlikeEverywhere(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host := e.person("Hana")
	id := e.pregameWithAIs(host) // three Random seats

	check := func(where string, seats []*nommiev1.Occupant, versioned bool, names []string) {
		t.Helper()
		requireSameNames(t, where, aiDisplayNames(seats), names)
		for i, o := range seats {
			a := o.GetAi()
			if a == nil {
				continue
			}
			if a.GetPersonality() != "random" || a.GetName() != "Random" || (a.GetVersion() != nil) != versioned {
				t.Errorf("%s: the AI in seat %d is %v, want Random, with a version: %t", where, i+1, a, versioned)
			}
		}
	}
	var seats []*nommiev1.Occupant
	for _, s := range pregameOf(t, host.game(id)).GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	names := requirePoolNames(t, "pregame", seats)
	check("pregame", seats, true, names)
	check("lobby", e.watchLobby(host, "").requireLobby(games(id), nil, nil).GetMyGames()[0].GetSeats(), false, names)

	finished := e.finishedWithAIs(host, ai.Random)
	names = []string{"", "HAL", "Ada", "Zen"}
	check("finished game", occupants(host.game(finished)), true, names)
	page, err := host.listFinished(10, "")
	if err != nil || len(page.GetGames()) != 1 {
		t.Fatalf("listing the finished games: %v, %v; want one", page, err)
	}
	seats = nil
	for _, s := range page.GetGames()[0].GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	check("finished list", seats, false, names)
}
