//go:build integration

package api_test

import (
	"encoding/base64"
	"net/http"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// listFinished asks for a page of the person's finished games.
func (p *gamer) listFinished(size int32, token string) (*nommiev1.ListFinishedGamesResponse, error) {
	hc := &http.Client{}
	p.g.t.Cleanup(hc.CloseIdleConnections)
	client := nommiev1connect.NewLobbyServiceClient(hc, p.g.base)
	return gcall(p, client.ListFinishedGames, &nommiev1.ListFinishedGamesRequest{PageSize: size, PageToken: token})
}

// finishedAt starts a game of the four people, the first hosting, and plays
// it to its end, every move at the instant.
func (g *gameEnv) finishedAt(at time.Time, people [4]*gamer) *gameTable {
	g.t.Helper()
	host := people[0]
	id, _ := host.create("table")
	for _, p := range people[1:] {
		gok(p, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: p.current(id)})
	}
	for _, p := range people {
		gok(p, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: p.current(id), Ready: true})
	}
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	storagetest.Advance(g.t, g.acc.pool, storage.GameID(id), at, storagetest.Finished)
	return &gameTable{g: g, id: id, seats: people}
}

// The finished games come a page at a time, newest first, each as the game
// itself shows it at the end: the people in their seats, each seat's total,
// and the winners.
func TestFinishedGamesArePagedNewestFirst(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	earlier := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	people := [4]*gamer{e.person("Hana"), e.person("Gus"), e.person("Ivy"), e.person("Jo")}
	hana := people[0]
	older := e.finishedAt(earlier, people)
	newer := e.finishedAt(later, people)

	first, err := hana.listFinished(1, "")
	if err != nil {
		t.Fatalf("listing the first page: %v", err)
	}
	if first.GetNextPageToken() == "" {
		t.Fatalf("the first page of one of two games has no next page")
	}
	second, err := hana.listFinished(1, first.GetNextPageToken())
	if err != nil {
		t.Fatalf("listing the second page: %v", err)
	}
	if second.GetNextPageToken() != "" {
		t.Errorf("the last page has a next page")
	}

	pages := []struct {
		res   *nommiev1.ListFinishedGamesResponse
		table *gameTable
		ended time.Time
	}{{first, newer, later}, {second, older, earlier}}
	for _, page := range pages {
		if len(page.res.GetGames()) != 1 {
			t.Fatalf("a page of one holds %d games", len(page.res.GetGames()))
		}
		game := page.res.GetGames()[0]
		if game.GetGameId() != page.table.id || game.GetName() != "table" {
			t.Fatalf("the page holds game %d %q, want game %d", game.GetGameId(), game.GetName(), page.table.id)
		}
		if got := game.GetEndedAt().AsTime(); !got.Equal(page.ended) {
			t.Errorf("game %d ended at %v, want %v", game.GetGameId(), got, page.ended)
		}
		fin := hana.game(page.table.id).GetFinished()
		if fin == nil {
			t.Fatalf("game %d is not finished", page.table.id)
		}
		seats := game.GetSeats()
		if len(seats) != 4 {
			t.Fatalf("game %d lists %d seats, want 4", game.GetGameId(), len(seats))
		}
		for i, seat := range seats {
			person := page.table.seats[i]
			if h := seat.GetOccupant().GetHuman(); h.GetUserId() != person.id || h.GetDisplayName() != person.name {
				t.Errorf("game %d seat %d holds %v, want %s", game.GetGameId(), i+1, seat.GetOccupant(), person.name)
			}
			if total := fin.GetGame().GetTotals()[i]; seat.GetScore() != total {
				t.Errorf("game %d seat %d: score %d, the game shows %d", game.GetGameId(), i+1, seat.GetScore(), total)
			}
			won := slices.Contains(fin.GetWinners(), nommiev1.Seat(i+1))
			if seat.GetWon() != won {
				t.Errorf("game %d seat %d: won %t, the game shows %t", game.GetGameId(), i+1, seat.GetWon(), won)
			}
		}
	}

	all, err := hana.listFinished(50, "")
	if err != nil {
		t.Fatalf("listing a page of fifty: %v", err)
	}
	if len(all.GetGames()) != 2 || all.GetNextPageToken() != "" {
		t.Errorf("a page of fifty holds %d games and next page %q, want both games and none", len(all.GetGames()), all.GetNextPageToken())
	}

	// Someone who sat in neither game has none.
	none, err := e.person("Kit").listFinished(5, "")
	if err != nil {
		t.Fatalf("listing for someone with no games: %v", err)
	}
	if len(none.GetGames()) != 0 || none.GetNextPageToken() != "" {
		t.Errorf("someone with no games has %v", none)
	}
}

func TestFinishedGamesRefuseAPageSizeOutOfRange(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Hana")
	for _, size := range []int32{-1, 0, 51} {
		_, err := p.listFinished(size, "")
		refused(t, err, wantInvalid("page_size"))
	}
	for _, size := range []int32{1, 50} {
		if _, err := p.listFinished(size, ""); err != nil {
			t.Errorf("a page of %d: %v", size, err)
		}
	}
}

func TestFinishedGamesRefuseAPageTokenTheServerDidNotGive(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	p := e.person("Hana")
	want := failure{connect.CodeInvalidArgument, nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR, nil}
	enc := base64.RawURLEncoding.EncodeToString
	for _, token := range []string{
		"not a token",
		enc([]byte("short")),
		enc(make([]byte, 17)),
		// The right length, naming no game.
		enc(make([]byte, 16)),
		// A game, and an end long before any the database can hold.
		enc([]byte{0x80, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1}),
	} {
		_, err := p.listFinished(5, token)
		refused(t, err, want)
	}
}
