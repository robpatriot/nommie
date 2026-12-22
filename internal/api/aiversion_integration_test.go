//go:build integration

package api_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// pregameWithAIs creates a game the host fills with three AI players, each
// Random at strong, and returns its id.
func (g *gameEnv) pregameWithAIs(host *gamer) int64 {
	g.t.Helper()
	id, _ := host.create("table")
	for range 3 {
		gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dStrong})
	}
	return id
}

// finishedWithAIs stores a finished game that the host sat in the first seat of
// and three AI players of the personality, each at strong and version 1.0, held
// in the other seats: a copy of the fixture game. It returns the game's id.
func (g *gameEnv) finishedWithAIs(host *gamer, personality string) int64 {
	g.t.Helper()
	at := time.Now()
	c := storagetest.Copy{Name: "table", Host: engine.PlayerID(host.id), Created: at, Started: at, Ended: at}
	c.Seats[0] = engine.Human{Player: engine.PlayerID(host.id), Joined: 1}
	for i, name := range []string{"", "HAL", "Ada", "Zen"} {
		if i == 0 {
			continue
		}
		c.Seats[i] = engine.AI{Personality: personality, Difficulty: ai.Strong, Version: engine.AIVersion{Major: 1, Minor: 0}, Name: name}
	}
	return int64(storagetest.CopyFinished(g.t, g.acc.pool, c).ID)
}

// requireCurrentVersion requires every AI player among the occupants to carry
// its personality's current version and returns how many there were.
func requireCurrentVersion(t *testing.T, where string, seats []*nommiev1.Occupant) int {
	t.Helper()
	n := 0
	for i, o := range seats {
		a := o.GetAi()
		if a == nil {
			continue
		}
		n++
		want, ok := ai.Version(a.GetPersonality())
		if !ok {
			t.Errorf("%s: the AI in seat %d has personality %q, which does not exist", where, i+1, a.GetPersonality())
			continue
		}
		got := a.GetVersion()
		if got == nil || got.GetMajor() != int32(want.Major) || got.GetMinor() != int32(want.Minor) {
			t.Errorf("%s: the AI in seat %d carries version %v, want %d.%d", where, i+1, got, want.Major, want.Minor)
		}
	}
	return n
}

func (g *gameEnv) setSeat(id int64, seat int, column, value string) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(g.t.Context(), time.Minute)
	defer cancel()
	// Seats are numbered from 0 in the database.
	tag, err := g.acc.pool.Exec(ctx, "UPDATE game_seats SET "+column+" = $1 WHERE game_id = $2 AND seat = $3", value, id, seat)
	if err != nil || tag.RowsAffected() != 1 {
		g.t.Fatalf("setting %s of seat %d: %v (%d rows)", column, seat, err, tag.RowsAffected())
	}
}

func TestASnapshotCarriesEachAIsVersionInEveryPhase(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id := g.pregameWithAIs(host)

	pre := host.game(id)
	var occ []*nommiev1.Occupant
	for _, s := range pregameOf(t, pre).GetSeats() {
		occ = append(occ, s.GetOccupant())
	}
	if n := requireCurrentVersion(t, "pregame", occ); n != 3 {
		t.Fatalf("the pregame shows %d AI players, want 3", n)
	}

	gok(host, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})

	phases := []struct {
		want nommiev1.Phase
		done func(engine.State) bool
	}{
		{nommiev1.Phase_PHASE_BIDDING, func(s engine.State) bool { return s.Phase() == engine.PhaseBidding }},
		{nommiev1.Phase_PHASE_TRUMP_SELECTION, func(s engine.State) bool { return s.Phase() == engine.PhaseTrumpSelection }},
		{nommiev1.Phase_PHASE_PLAYING, func(s engine.State) bool { return s.Phase() == engine.PhasePlaying }},
	}
	check := func(game int64, want nommiev1.Phase) {
		t.Helper()
		snap := host.game(game)
		if got := phaseOf(snap); got != want {
			t.Fatalf("the game is in %v, want %v", got, want)
		}
		if n := requireCurrentVersion(t, want.String(), occupants(snap)); n != 3 {
			t.Errorf("%v: %d AI players shown, want 3", want, n)
		}
	}
	for _, p := range phases {
		storagetest.Advance(t, g.acc.pool, storage.GameID(id), time.Now(), p.done)
		check(id, p.want)
	}
	// A finished game of the same seats is a copy, not this game played out.
	check(g.finishedWithAIs(host, ai.Random), nommiev1.Phase_PHASE_FINISHED)
}

// A stored version is read as it is, so a snapshot must carry both numbers,
// not only the major or a minor of 0.
func TestASnapshotCarriesBothNumbersOfAStoredVersion(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id := g.pregameWithAIs(host)

	setVersion := func(seat int, major, minor int16) {
		t.Helper()
		tag, err := g.acc.pool.Exec(t.Context(),
			"UPDATE game_seats SET ai_version_major = $1, ai_version_minor = $2 WHERE game_id = $3 AND seat = $4",
			major, minor, id, seat)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("setting the version of seat %d: %v (%d rows)", seat, err, tag.RowsAffected())
		}
	}
	want := map[int][2]int32{1: {2, 10}, 2: {3, 7}, 3: {1, 12}}
	check := func(where string, seats []*nommiev1.Occupant) {
		t.Helper()
		for seat, v := range want {
			got := seats[seat].GetAi().GetVersion()
			if got.GetMajor() != v[0] || got.GetMinor() != v[1] {
				t.Errorf("%s: seat %d carries %v, want %d.%d", where, seat+1, got, v[0], v[1])
			}
		}
	}
	for seat, v := range want {
		setVersion(seat, int16(v[0]), int16(v[1]))
	}

	var pre []*nommiev1.Occupant
	for _, s := range pregameOf(t, host.game(id)).GetSeats() {
		pre = append(pre, s.GetOccupant())
	}
	check("pregame", pre)

	gok(host, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	// The start stamps the code's current version; store the others again.
	for seat, v := range want {
		setVersion(seat, int16(v[0]), int16(v[1]))
	}
	check("started game", occupants(host.game(id)))
}

// The lobby's lists and the finished games state no version for an AI seat,
// while the game's own snapshot does.
func TestTheLobbyAndTheFinishedGamesSendNoAIVersion(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	host := e.person("Hana")
	id := e.pregameWithAIs(host)

	requireNoVersion := func(where string, seats []*nommiev1.Occupant) {
		t.Helper()
		n := 0
		for i, o := range seats {
			if o.GetAi() == nil {
				continue
			}
			n++
			if o.GetAi().GetVersion() != nil {
				t.Errorf("%s: the AI in seat %d carries version %v, want none", where, i+1, o.GetAi().GetVersion())
			}
		}
		if n != 3 {
			t.Errorf("%s: %d AI seats listed, want 3", where, n)
		}
	}
	requireVersion := func(where string, game int64) {
		t.Helper()
		if n := requireCurrentVersion(t, where, occupantsOfAny(host.game(game))); n != 3 {
			t.Errorf("%s: the game's own snapshot shows %d AI players, want 3", where, n)
		}
	}

	lobby := e.watchLobby(host, "")
	lists := lobby.requireLobby(games(id), nil, nil)
	requireNoVersion("lobby, pregame", lists.GetMyGames()[0].GetSeats())
	requireVersion("pregame", id)

	gok(host, e.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, e.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	lists = lobby.until(games(id), nil, nil)
	for !lists.GetMyGames()[0].GetStarted() {
		lists = lobby.until(games(id), nil, nil)
	}
	requireNoVersion("lobby, started", lists.GetMyGames()[0].GetSeats())
	requireVersion("started game", id)

	finished := e.finishedWithAIs(host, ai.Random)
	page, err := host.listFinished(10, "")
	if err != nil {
		t.Fatalf("listing the finished games: %v", err)
	}
	if len(page.GetGames()) != 1 {
		t.Fatalf("%d finished games listed, want 1", len(page.GetGames()))
	}
	var seats []*nommiev1.Occupant
	for _, s := range page.GetGames()[0].GetSeats() {
		seats = append(seats, s.GetOccupant())
	}
	requireNoVersion("finished games", seats)
	requireVersion("finished game", finished)
}

// occupantsOfAny returns the seats of a game in any phase.
func occupantsOfAny(s *nommiev1.GameSnapshot) []*nommiev1.Occupant {
	if s.GetPregame() != nil {
		var seats []*nommiev1.Occupant
		for _, seat := range s.GetPregame().GetSeats() {
			seats = append(seats, seat.GetOccupant())
		}
		return seats
	}
	return occupants(s)
}

func TestAStandInCarriesAVersion(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	cat := tb.seats[2]
	gok(cat, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: cat.current(tb.id)})

	seats := occupants(tb.seats[0].game(tb.id))
	if n := requireCurrentVersion(t, "stand-in", seats[2:3]); n != 1 {
		t.Fatalf("seat 3 holds no AI player after its human left")
	}
}

func TestAnAbandonedGameCarriesTheVersionsOfItsAIs(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id := g.pregameWithAIs(host)
	gok(host, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	gok(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: host.current(id)})
	gok(host, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: host.current(id)})

	snap := host.game(id)
	if snap.GetAbandoned() == nil {
		t.Fatalf("the game is in %v, not abandoned, after its only human left", phaseOf(snap))
	}
	// The three the host added and the one standing in for the host.
	if n := requireCurrentVersion(t, "abandoned", occupants(snap)); n != 4 {
		t.Errorf("%d AI players shown, want 4", n)
	}
}

func TestAddAIAndChangeAIHaveNoFieldForAVersion(t *testing.T) {
	for _, m := range []protoreflect.MessageDescriptor{
		(&nommiev1.AddAIRequest{}).ProtoReflect().Descriptor(),
		(&nommiev1.ChangeAIRequest{}).ProtoReflect().Descriptor(),
	} {
		fields := m.Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			if f.Message() != nil && f.Message().FullName() == (&nommiev1.AiVersion{}).ProtoReflect().Descriptor().FullName() {
				t.Errorf("%s has field %s of the AI version", m.Name(), f.Name())
			}
			// The one field called version is the game's own.
			if f.Name() == "version" && f.Kind() != protoreflect.Int64Kind {
				t.Errorf("%s: field version is a %v, want the game's int64", m.Name(), f.Kind())
			}
		}
	}
}

func TestAPregameListsTheSeatsWhoseAIIsNotOffered(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id, _ := host.create("table")
	gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dStrong})
	gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pRandom, Difficulty: dWeak})
	gok(host, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: host.current(id), Personality: pReckoner, Difficulty: dStrong})

	if got := pregameOf(t, host.game(id)).GetUnofferedAiSeats(); len(got) != 0 {
		t.Fatalf("every AI is offered, yet seats %v are listed", got)
	}

	// Seat 2 (index 1) loses its personality, seat 4 (index 3) its difficulty;
	// seat 3 stays offered, and seat 1 is the host's.
	g.setSeat(id, 1, "ai_personality", "retired")
	g.setSeat(id, 3, "ai_difficulty", "weak")

	got := pregameOf(t, host.game(id)).GetUnofferedAiSeats()
	want := []nommiev1.Seat{nommiev1.Seat_SEAT_2, nommiev1.Seat_SEAT_4}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("unoffered_ai_seats is %v, want %v", got, want)
	}
	// Every viewer sees the same list.
	other := g.person("Gus")
	got = pregameOf(t, other.game(id)).GetUnofferedAiSeats()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("a visitor sees %v, want %v", got, want)
	}
}

func TestStartGameWithAnUnofferedAIIsRefusedAsNotOffered(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	host := g.person("Hana")
	id := g.pregameWithAIs(host)
	gok(host, g.client.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: host.current(id), Ready: true})
	g.setSeat(id, 2, "ai_personality", "retired")
	before := host.game(id)

	_, err := gcall(host, g.client.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: before.GetVersion()})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_AI_NOT_OFFERED))
	host.unchanged(id, before)
}
