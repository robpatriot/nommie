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

// Criterion 13: an AI the host added carries its display name in the game's
// snapshot at every phase, in the lobby's list and in the finished games,
// alongside the personality's name.
func TestAnAIAddedByTheHostCarriesItsDisplayNameEverywhere(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host := e.person("Hana")
	id := e.pregameWithAIs(host)

	pregame := host.game(id)
	var seats []*nommiev1.Occupant
	for _, s := range pregameOf(t, pregame).GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	names := requirePoolNames(t, "pregame", seats)
	for i, o := range seats {
		if a := o.GetAi(); a != nil && a.GetName() != "Random" {
			t.Errorf("pregame: the AI in seat %d has the personality name %q, want Random", i+1, a.GetName())
		}
	}

	lobby := e.watchLobby(host, "")
	lists := lobby.requireLobby(games(id), nil, nil)
	requireSameNames(t, "lobby, pregame", aiDisplayNames(lists.GetMyGames()[0].GetSeats()), names)

	gok(host, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, e.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	requireSameNames(t, "started", aiDisplayNames(occupantsOfAny(host.game(id))), names)

	finished := e.finishedWithAIs(host, ai.Random)
	want := []string{"", "HAL", "Ada", "Zen"}
	requireSameNames(t, "finished game", aiDisplayNames(occupantsOfAny(host.game(finished))), want)
	page, err := host.listFinished(10, "")
	if err != nil {
		t.Fatalf("listing the finished games: %v", err)
	}
	if len(page.GetGames()) != 1 {
		t.Fatalf("%d finished games listed, want 1", len(page.GetGames()))
	}
	var listed []*nommiev1.Occupant
	for _, s := range page.GetGames()[0].GetSeats() {
		listed = append(listed, s.GetOccupant())
	}
	requireSameNames(t, "finished list", aiDisplayNames(listed), want)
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

// A stand-in is drawn a name that clashes with no human's display name at the
// table, the leaver's included.
func TestAStandInsDisplayNameIsNotAnyPersonsAtTheTable(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	for range 10 {
		tb := e.startedTable("ada", "hal", "zen", "orac")
		leaver := tb.seats[1]
		gok(leaver, e.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: leaver.current(tb.id)})
		standIn := occupants(tb.seats[0].game(tb.id))[1].GetAi()
		if standIn == nil {
			t.Fatal("seat 2 holds no AI after its person left")
		}
		for _, person := range []string{"ada", "hal", "zen", "orac"} {
			if strings.EqualFold(standIn.GetDisplayName(), person) {
				t.Fatalf("the stand-in is named %q, as a person at the table is", standIn.GetDisplayName())
			}
		}
	}
}
