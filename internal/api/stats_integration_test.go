//go:build integration

package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

func (g *gameEnv) statsClient() nommiev1connect.StatsServiceClient {
	hc := &http.Client{}
	g.t.Cleanup(hc.CloseIdleConnections)
	return nommiev1connect.NewStatsServiceClient(hc, g.base, compatible())
}

func (p *gamer) stats() *nommiev1.GetStatsResponse {
	p.g.t.Helper()
	return gok(p, p.g.statsClient().GetStats, &nommiev1.GetStatsRequest{})
}

// requireStatsOfGames requires the totals of that many finished games, every
// one of them played by people alone and so wholly their own rounds.
func requireStatsOfGames(t *testing.T, s *nommiev1.GetStatsResponse, games int32) {
	t.Helper()
	if s.GetGames() != games || s.GetRounds() != 26*games || s.GetTricks() != 184*games {
		t.Errorf("%d games, %d rounds, %d tricks; want %d, %d, %d",
			s.GetGames(), s.GetRounds(), s.GetTricks(), games, 26*games, 184*games)
	}
	if of := s.GetBidsMade().GetCaller().GetOf() + s.GetBidsMade().GetOthers().GetOf(); of != 104*games {
		t.Errorf("the bids are out of %d, want %d", of, 104*games)
	}
	if s.GetWinningScore().GetCount() != games {
		t.Errorf("the winning score is over %d games, want %d", s.GetWinningScore().GetCount(), games)
	}
}

func recordsOf(s *nommiev1.GetStatsResponse) map[string]*nommiev1.StatsRecord {
	r := s.GetRecords()
	return map[string]*nommiev1.StatsRecord{
		"highest score":    r.GetHighestScore(),
		"longest run":      r.GetLongestRun(),
		"highest bid":      r.GetHighestBid(),
		"biggest win":      r.GetBiggestWin(),
		"biggest comeback": r.GetBiggestComeback(),
	}
}

func TestStatsNeedASession(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, err := e.statsClient().GetStats(ctx, connect.NewRequest(&nommiev1.GetStatsRequest{}))
	refused(t, err, failure{connect.CodeUnauthenticated, nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED, nil})
}

// With no finished game there is nothing to count and nobody holds a record.
// The AI players are still listed, in the order they are offered.
func TestStatsWithNoFinishedGame(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	s := e.person("Hana").stats()
	requireStatsOfGames(t, s, 0)
	for what, r := range recordsOf(s) {
		if r != nil {
			t.Errorf("%s: %v, want nobody", what, r)
		}
	}
	players := s.GetAiPlayers()
	if len(players) != len(ai.Personalities()) {
		t.Fatalf("%d AI players, want %d", len(players), len(ai.Personalities()))
	}
	for i, label := range ai.Personalities() {
		version, _ := ai.Version(label)
		p := players[i]
		if p.GetPersonality() != label || p.GetVersion().GetMajor() != int32(version.Major) || p.GetVersion().GetMinor() != int32(version.Minor) {
			t.Errorf("AI player %d is %v, want %s at %v", i, p, label, version)
		}
	}
}

// Each caller's figures are their own, apart from everyone else's.
func TestStatsSetTheCallerApart(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	ended := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)
	people := [4]*gamer{e.person("Hana"), e.person("Gus"), e.person("Ivy"), e.person("Jo")}
	tb := e.finishedAt(ended, people)

	// What each seat made, as the game itself shows it.
	var made [4]int32
	var chose [4]int32
	rounds := people[0].game(tb.id).GetFinished().GetGame().GetCompleted()
	if len(rounds) != 26 {
		t.Fatalf("the game shows %d rounds", len(rounds))
	}
	for _, r := range rounds {
		for seat, m := range r.GetMade() {
			if m {
				made[seat]++
			}
		}
		chose[r.GetTrumpChooser()-nommiev1.Seat_SEAT_1]++
	}
	total := made[0] + made[1] + made[2] + made[3]

	requireCaller := func(p *gamer, rounds, made, choices int32) {
		t.Helper()
		s := p.stats()
		requireStatsOfGames(t, s, 1)
		bids := s.GetBidsMade()
		if bids.GetCaller().GetOf() != rounds || bids.GetCaller().GetCount() != made ||
			bids.GetOthers().GetOf() != 104-rounds || bids.GetOthers().GetCount() != total-made {
			t.Errorf("%s: bids made %v, want the caller's %d of %d and others' %d of %d",
				p.name, bids, made, rounds, total-made, 104-rounds)
		}
		var caller, others int32
		for _, trump := range s.GetTrumps() {
			caller += trump.GetChosen().GetCaller().GetCount()
			others += trump.GetChosen().GetOthers().GetCount()
			if of := trump.GetChosen().GetCaller().GetOf(); of != choices {
				t.Errorf("%s: %v is a share of %d choices, want %d", p.name, trump.GetTrump(), of, choices)
			}
		}
		if caller != choices || others != 26-choices {
			t.Errorf("%s: the caller made %d choices and others %d, want %d and %d", p.name, caller, others, choices, 26-choices)
		}
	}
	for seat, p := range people {
		requireCaller(p, 26, made[seat], chose[seat])
	}
	requireCaller(e.person("Kit"), 0, 0, 0)

	// The highest score's holder, as the game shows the totals: an equal
	// score goes to the lower seat.
	totals := people[0].game(tb.id).GetFinished().GetGame().GetTotals()
	best := 0
	for seat, v := range totals {
		if v > totals[best] {
			best = seat
		}
	}
	record := people[1].stats().GetRecords().GetHighestScore()
	if record.GetUserId() != people[best].id || record.GetDisplayName() != people[best].name ||
		record.GetValue() != totals[best] || !record.GetEndedAt().AsTime().Equal(ended) {
		t.Errorf("the highest score is %v, want %d by %s ended %v", record, totals[best], people[best].name, ended)
	}
}

// A finished game counts, a locked one included, and a game in progress or
// not yet started does not. One an admin deletes stops counting.
func TestStatsCountTheFinishedGames(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	people := [4]*gamer{e.person("Hana"), e.person("Gus"), e.person("Ivy"), e.person("Jo")}
	hana := people[0]
	hana.create("waiting")
	running := e.startedTable("Ann", "Ben", "Cat", "Don")
	for range 12 {
		actor, snap := running.toAct(running.seats[0].game(running.id))
		running.move(actor, snap, 1)
	}
	requireStatsOfGames(t, hana.stats(), 0)

	at := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)
	open := e.finishedAt(at, people)
	requireStatsOfGames(t, hana.stats(), 1)

	locked := e.finishedAt(at.Add(time.Hour), people)
	if _, err := e.acc.pool.Exec(t.Context(), "UPDATE games SET join_code = 'AB23' WHERE id = $1", locked.id); err != nil {
		t.Fatalf("locking the game: %v", err)
	}
	outsider := e.person("Kit")
	_, err := outsider.get(locked.id)
	refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_GAME_LOCKED))
	requireStatsOfGames(t, outsider.stats(), 2)

	admin := e.newAdmin("Root")
	for i, tb := range []*gameTable{locked, open} {
		// The admin reads nothing of a locked game: the version is a seat's.
		version := hana.current(tb.id)
		gok(admin, e.client.DeleteGame, &nommiev1.DeleteGameRequest{GameId: tb.id, Version: version})
		requireStatsOfGames(t, outsider.stats(), int32(1-i))
	}
	for what, r := range recordsOf(outsider.stats()) {
		if r != nil {
			t.Errorf("%s after every finished game is deleted: %v", what, r)
		}
	}
}

// A game in which nobody is a person gives no record.
func TestStatsRecordNothingForNobody(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	version, _ := ai.Version(ai.Random)
	at := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)
	c := storagetest.Copy{Name: "table", Created: at, Started: at, Ended: at}
	for i, name := range []string{"HAL", "Ada", "Zen", "Max"} {
		c.Seats[i] = engine.AI{Personality: ai.Random, Difficulty: ai.Strong, Version: version, Name: name}
	}
	storagetest.CopyFinished(t, e.acc.pool, c)
	s := e.person("Kit").stats()
	if s.GetGames() != 1 || s.GetBidsMade().GetOthers().GetOf() != 0 || s.GetBidsMade().GetCaller().GetOf() != 0 {
		t.Errorf("games %d, bids %v; want one game and no person's bid", s.GetGames(), s.GetBidsMade())
	}
	for what, r := range recordsOf(s) {
		if r != nil {
			t.Errorf("%s: %v, want nobody", what, r)
		}
	}
	for _, p := range s.GetAiPlayers() {
		if p.GetPersonality() == ai.Random && (p.GetPicked().GetCount() != 4 || p.GetPicked().GetOf() != 4 || p.GetScore().GetCount() != 4) {
			t.Errorf("the random player is %v, want all four seats", p)
		}
	}
}
