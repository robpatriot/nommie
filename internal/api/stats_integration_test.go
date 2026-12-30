//go:build integration

package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
	"github.com/robpatriot/nommie/internal/stats"
	"github.com/robpatriot/nommie/internal/storage"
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

// wireCharacter is the character as the wire should carry it.
func wireCharacter(c *stats.Character) *nommiev1.StatsCharacter {
	if c == nil {
		return nil
	}
	trumps := map[engine.Trump]nommiev1.Trump{
		engine.TrumpClubs:    nommiev1.Trump_TRUMP_CLUBS,
		engine.TrumpDiamonds: nommiev1.Trump_TRUMP_DIAMONDS,
		engine.TrumpHearts:   nommiev1.Trump_TRUMP_HEARTS,
		engine.TrumpSpades:   nommiev1.Trump_TRUMP_SPADES,
		engine.NoTrumps:      nommiev1.Trump_TRUMP_NONE,
	}
	return &nommiev1.StatsCharacter{
		UserId:      int64(c.Holder),
		DisplayName: c.Name,
		Share:       &nommiev1.Tally{Count: int32(c.Share.Count), Of: int32(c.Share.Of)},
		Trump:       trumps[c.Trump],
	}
}

// The characters and the leaderboard reach the wire as the figures have them,
// for the caller who asks.
func TestStatsNamePeople(t *testing.T) {
	t.Parallel()
	e := newGameEnv(t)
	people := [4]*gamer{e.person("Hana"), e.person("Gus"), e.person("Ivy"), e.person("Jo")}
	outsider := e.person("Kit")

	none := outsider.stats()
	if board := none.GetLeaderboard(); board == nil || board.GetGamesNeeded() == 0 ||
		board.GetCallerGames() != 0 || len(board.GetPlaces()) != 0 {
		t.Errorf("the leaderboard of no games is %v, want it set with nobody on it", board)
	}
	if c := none.GetCharacters(); c != nil {
		t.Errorf("the characters of no games are %v, want unset", c)
	}

	// Enough games for all four to qualify.
	ended := time.Date(2023, 5, 1, 9, 30, 0, 0, time.UTC)
	for i := range 5 {
		e.finishedAt(ended.Add(time.Duration(i)*time.Hour), people)
	}
	var games []storage.PlayedGame
	read := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if err := pgx.BeginTxFunc(t.Context(), e.acc.pool, read, func(tx pgx.Tx) (err error) {
		games, err = storage.PlayedGames(t.Context(), tx)
		return err
	}); err != nil {
		t.Fatalf("reading the finished games: %v", err)
	}

	for _, caller := range []*gamer{people[2], outsider} {
		want := stats.Compute(games, engine.PlayerID(caller.id))
		// Someone always holds the trump character over five games.
		if want.Characters == nil || want.Characters.TrumpDevotee == nil || len(want.Leaderboard.Places) != 4 {
			t.Fatalf("%s: too little to translate: %+v and %+v", caller.name, want.Characters, want.Leaderboard)
		}
		characters := &nommiev1.StatsCharacters{
			Boldest:        wireCharacter(want.Characters.Boldest),
			MostCautious:   wireCharacter(want.Characters.MostCautious),
			ZeroSpecialist: wireCharacter(want.Characters.ZeroSpecialist),
			TrumpDevotee:   wireCharacter(want.Characters.TrumpDevotee),
		}
		board := &nommiev1.StatsLeaderboard{
			GamesNeeded: int32(want.Leaderboard.GamesNeeded),
			CallerGames: int32(want.Leaderboard.ViewerGames),
		}
		for _, p := range want.Leaderboard.Places {
			board.Places = append(board.Places, &nommiev1.StatsPlace{
				Position:    int32(p.Position),
				UserId:      int64(p.Player),
				DisplayName: p.Name,
				Score:       &nommiev1.Mean{Total: int64(p.Score.Total), Count: int32(p.Score.Count)},
				Won:         &nommiev1.Tally{Count: int32(p.Won.Count), Of: int32(p.Won.Of)},
			})
		}

		got := caller.stats()
		if !proto.Equal(got.GetCharacters(), characters) {
			t.Errorf("%s: characters %v, want %v", caller.name, got.GetCharacters(), characters)
		}
		if !proto.Equal(got.GetLeaderboard(), board) {
			t.Errorf("%s: leaderboard %v, want %v", caller.name, got.GetLeaderboard(), board)
		}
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
