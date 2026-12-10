//go:build integration

package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

func pregameOf(t testing.TB, s *nommiev1.GameSnapshot) *nommiev1.PregameState {
	t.Helper()
	l := s.GetPregame()
	if l == nil {
		t.Fatalf("the game is in %v, want its pregame", phaseOf(s))
	}
	if len(l.GetSeats()) != 4 {
		t.Fatalf("an unstarted game lists %d seats, want 4", len(l.GetSeats()))
	}
	return l
}

func isFree(o *nommiev1.Occupant) bool { return o.GetHuman() == nil && o.GetAi() == nil }

func seatsAre(t testing.TB, what string, got []nommiev1.Seat, want ...nommiev1.Seat) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

const (
	seat1 = nommiev1.Seat_SEAT_1
	seat2 = nommiev1.Seat_SEAT_2
	seat3 = nommiev1.Seat_SEAT_3
	seat4 = nommiev1.Seat_SEAT_4
)

// Every call of GameService once on its ordinary path: the answer is checked,
// and so is the effect, read back with GetGame.
func TestEveryCallOnItsOrdinaryPath(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, bo, cy, dee, eve := g.person("Hana"), g.person("Bo"), g.person("Cy"), g.person("Dee"), g.person("Eve")

	// CreateGame: the name is trimmed; the caller is seated, first, as host.
	id, version := hana.create("  Friday night  ")
	if id == 0 || version != 1 {
		t.Fatalf("CreateGame answered game %d version %d, want a game at version 1", id, version)
	}
	snap := eve.game(id)
	if snap.GetGameId() != id || snap.GetName() != "Friday night" || snap.GetVersion() != 1 {
		t.Fatalf("snapshot of the new game: id %d name %q version %d", snap.GetGameId(), snap.GetName(), snap.GetVersion())
	}
	pregame := pregameOf(t, snap)
	if human := pregame.GetSeats()[0].GetOccupant().GetHuman(); human.GetUserId() != hana.id || human.GetDisplayName() != "Hana" {
		t.Errorf("seat 1 holds %v, want Hana", pregame.GetSeats()[0])
	}
	for i := 1; i < 4; i++ {
		if !isFree(pregame.GetSeats()[i].GetOccupant()) {
			t.Errorf("seat %d holds %v, want it free", i+1, pregame.GetSeats()[i])
		}
	}
	if pregame.GetHostUserId() != hana.id {
		t.Errorf("host is %d, want %d", pregame.GetHostUserId(), hana.id)
	}
	seatsAre(t, "free_seats", pregame.GetFreeSeats(), seat2, seat3, seat4)
	seatsAre(t, "not_ready_seats", pregame.GetNotReadySeats(), seat1)
	if pregame.GetViewerIsHost() || pregame.GetJoin() != nommiev1.JoinOption_JOIN_OPTION_FREE_SEAT || snap.GetViewer().GetSeat() != 0 {
		t.Errorf("a viewer with no seat sees host=%v join=%v seat=%v", pregame.GetViewerIsHost(), pregame.GetJoin(), snap.GetViewer().GetSeat())
	}
	own := hana.game(id)
	if !pregameOf(t, own).GetViewerIsHost() || own.GetViewer().GetSeat() != seat1 ||
		pregameOf(t, own).GetJoin() != nommiev1.JoinOption_JOIN_OPTION_NOT_OFFERED {
		t.Errorf("the host's own snapshot: %v", own)
	}

	// step makes a change that must move the version by exactly one, and
	// checks the answer against what GetGame then reports.
	step := func(label string, f func(v int64) (int64, error)) *nommiev1.GameSnapshot {
		t.Helper()
		before := eve.current(id)
		got, err := f(before)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got != before+1 {
			t.Fatalf("%s: answered version %d, want %d", label, got, before+1)
		}
		after := eve.game(id)
		if after.GetVersion() != got {
			t.Fatalf("%s: answered version %d but GetGame reports %d", label, got, after.GetVersion())
		}
		return after
	}
	// nothing makes a request that changes nothing: the version stays.
	nothing := func(label string, f func(v int64) (int64, error)) {
		t.Helper()
		before := eve.game(id)
		got, err := f(before.GetVersion())
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got != before.GetVersion() {
			t.Fatalf("%s: answered version %d, want it unchanged at %d", label, got, before.GetVersion())
		}
		eve.unchanged(id, before)
	}
	join := func(p *gamer) func(int64) (int64, error) {
		return func(v int64) (int64, error) {
			return gver(p, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})
		}
	}
	ready := func(p *gamer, on bool) func(int64) (int64, error) {
		return func(v int64) (int64, error) {
			return gver(p, c.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: v, Ready: on})
		}
	}
	addAI := func(d nommiev1.AiDifficulty) func(int64) (int64, error) {
		return func(v int64) (int64, error) {
			return gver(hana, c.AddAI, &nommiev1.AddAIRequest{
				GameId: id, Version: v, Personality: nommiev1.AiPersonality_AI_PERSONALITY_RANDOM, Difficulty: d,
			})
		}
	}

	// JoinGame takes the lowest free seat.
	snap = step("Bo joins", join(bo))
	pregame = pregameOf(t, snap)
	if h := pregame.GetSeats()[1].GetOccupant().GetHuman(); h.GetUserId() != bo.id || h.GetDisplayName() != "Bo" {
		t.Errorf("seat 2 holds %v, want Bo", pregame.GetSeats()[1])
	}
	seatsAre(t, "free_seats", pregame.GetFreeSeats(), seat3, seat4)
	if got := bo.game(id).GetViewer().GetSeat(); got != seat2 {
		t.Errorf("Bo's seat is %v, want SEAT_2", got)
	}

	// AddAI puts an AI player in the lowest free seat.
	snap = step("AI added", addAI(nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG))
	pregame = pregameOf(t, snap)
	ai3 := pregame.GetSeats()[2].GetOccupant().GetAi()
	if ai3.GetPersonality() != nommiev1.AiPersonality_AI_PERSONALITY_RANDOM ||
		ai3.GetDifficulty() != nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG || ai3.GetOriginal() != nil {
		t.Errorf("seat 3 holds %v, want the strong random AI the host added", pregame.GetSeats()[2])
	}
	seatsAre(t, "free_seats", pregame.GetFreeSeats(), seat4)

	// ChangeAI replaces the AI player in a seat; asking for what is there
	// changes nothing.
	changeAI := func(d nommiev1.AiDifficulty) func(int64) (int64, error) {
		return func(v int64) (int64, error) {
			return gver(hana, c.ChangeAI, &nommiev1.ChangeAIRequest{
				GameId: id, Version: v, Seat: seat3,
				Personality: nommiev1.AiPersonality_AI_PERSONALITY_RANDOM, Difficulty: d,
			})
		}
	}
	snap = step("AI changed", changeAI(nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM))
	if got := pregameOf(t, snap).GetSeats()[2].GetOccupant().GetAi().GetDifficulty(); got != nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM {
		t.Errorf("seat 3's difficulty is %v, want medium", got)
	}
	nothing("AI changed to what it is", changeAI(nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM))

	snap = step("second AI added", addAI(nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK))
	pregame = pregameOf(t, snap)
	if got := pregame.GetSeats()[3].GetOccupant().GetAi().GetDifficulty(); got != nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK {
		t.Errorf("seat 4 holds %v, want the weak AI", pregame.GetSeats()[3])
	}
	seatsAre(t, "free_seats", pregame.GetFreeSeats())
	if got := pregameOf(t, eve.game(id)).GetJoin(); got != nommiev1.JoinOption_JOIN_OPTION_AI_SEAT {
		t.Errorf("with no free seat and AI players seated, join is %v, want AI_SEAT", got)
	}

	// SetReady says whether the caller is ready; saying it again changes
	// nothing.
	snap = step("Bo ready", ready(bo, true))
	pregame = pregameOf(t, snap)
	if !pregame.GetSeats()[1].GetReady() {
		t.Error("Bo is not shown as ready")
	}
	seatsAre(t, "not_ready_seats", pregame.GetNotReadySeats(), seat1)
	nothing("Bo ready again", ready(bo, true))
	snap = step("Hana ready", ready(hana, true))
	seatsAre(t, "not_ready_seats", pregameOf(t, snap).GetNotReadySeats())

	// RemoveAI frees an AI player's seat. A change to the table clears the
	// other people's ready flags and not the flag of the one who made it.
	snap = step("AI removed", func(v int64) (int64, error) {
		return gver(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v, Seat: seat4})
	})
	pregame = pregameOf(t, snap)
	if !isFree(pregame.GetSeats()[3].GetOccupant()) {
		t.Errorf("seat 4 holds %v, want it free", pregame.GetSeats()[3])
	}
	if pregame.GetSeats()[1].GetReady() || !pregame.GetSeats()[0].GetReady() {
		t.Errorf("after the host changed the table, ready flags are %v %v, want Bo cleared and Hana kept",
			pregame.GetSeats()[0].GetReady(), pregame.GetSeats()[1].GetReady())
	}

	// TakeAISeat takes the seat of the lowest-seated AI player when no seat is
	// free.
	step("AI added back", addAI(nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK))
	snap = step("Cy takes an AI seat", func(v int64) (int64, error) {
		return gver(cy, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: id, Version: v})
	})
	pregame = pregameOf(t, snap)
	if h := pregame.GetSeats()[2].GetOccupant().GetHuman(); h.GetUserId() != cy.id {
		t.Errorf("seat 3 holds %v, want Cy in the seat of the lowest-seated AI", pregame.GetSeats()[2])
	}
	if got := pregame.GetSeats()[3].GetOccupant().GetAi().GetDifficulty(); got != nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK {
		t.Errorf("seat 4 holds %v, want the AI that was not taken", pregame.GetSeats()[3])
	}
	if pregame.GetSeats()[0].GetReady() {
		t.Error("taking an AI's seat is a change to the table and must clear Hana's flag")
	}

	// RemovePlayer frees the seat of another person.
	step("AI removed again", func(v int64) (int64, error) {
		return gver(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v, Seat: seat4})
	})
	step("Dee joins", join(dee))
	if got := dee.game(id).GetViewer().GetSeat(); got != seat4 {
		t.Errorf("Dee's seat is %v, want SEAT_4", got)
	}
	snap = step("Dee removed", func(v int64) (int64, error) {
		return gver(hana, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: dee.id})
	})
	if !isFree(pregameOf(t, snap).GetSeats()[3].GetOccupant()) || dee.game(id).GetViewer().GetSeat() != 0 {
		t.Errorf("after Dee was removed seat 4 holds %v", pregameOf(t, snap).GetSeats()[3])
	}

	// LeaveGame in the pregame frees the seat and deletes nothing while a human
	// remains.
	var left *nommiev1.LeaveGameResponse
	snap = step("Cy leaves", func(v int64) (int64, error) {
		left = gok(cy, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: v})
		return left.GetVersion(), nil
	})
	if left.GetDeleted() {
		t.Error("Cy's leaving deleted an unstarted game that still held two people")
	}
	if !isFree(pregameOf(t, snap).GetSeats()[2].GetOccupant()) {
		t.Errorf("seat 3 holds %v after Cy left", pregameOf(t, snap).GetSeats()[2])
	}
	step("Cy joins again", join(cy))
	step("Dee joins again", join(dee))
	if cy.game(id).GetViewer().GetSeat() != seat3 || dee.game(id).GetViewer().GetSeat() != seat4 {
		t.Error("the people did not take the lowest free seats, in order")
	}

	// StartGame: the game begins once four are seated and all are ready.
	for _, p := range []*gamer{hana, bo, cy, dee} {
		step(p.name+" ready", ready(p, true))
	}
	pregame = pregameOf(t, eve.game(id))
	seatsAre(t, "free_seats", pregame.GetFreeSeats())
	seatsAre(t, "not_ready_seats", pregame.GetNotReadySeats())
	started := step("started", func(v int64) (int64, error) {
		return gver(hana, c.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: v})
	})
	if started.GetBidding() == nil {
		t.Fatalf("a started game is in %v, want bidding", phaseOf(started))
	}
	tb := &gameTable{g: g, id: id, seats: [4]*gamer{hana, bo, cy, dee}}
	for i, p := range tb.seats {
		s := p.game(id)
		if s.GetViewer().GetSeat() != nommiev1.Seat(i+1) {
			t.Errorf("%s's seat is %v, want seat %d", p.name, s.GetViewer().GetSeat(), i+1)
		}
		r := roundOf(s)
		if r.GetNumber() != 1 || r.GetHandSize() != 13 || len(r.GetHand()) != 13 {
			t.Errorf("%s sees round %d with hand size %d and %d cards, want round 1 of 13", p.name, r.GetNumber(), r.GetHandSize(), len(r.GetHand()))
		}
	}
	if got := len(handOf(eve.game(id))); got != 0 {
		t.Errorf("a spectator sees %d cards", got)
	}

	// LeaveGame in a started game gives the seat to an AI player, and
	// TakeSeatBack returns it, with the hand.
	cyHand := cardSet(handOf(cy.game(id)))
	snap = step("Cy leaves the started game", func(v int64) (int64, error) {
		left = gok(cy, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: v})
		return left.GetVersion(), nil
	})
	if left.GetDeleted() {
		t.Error("a started game is never deleted by someone leaving it")
	}
	away := cy.game(id)
	if away.GetViewer().GetSeat() != 0 || away.GetViewer().GetAwayFrom() != seat3 ||
		!progressOf(away).GetCanTakeSeatBack() || len(handOf(away)) != 0 {
		t.Errorf("Cy, having left, sees seat %v away from %v can-take-back %v with %d cards",
			away.GetViewer().GetSeat(), away.GetViewer().GetAwayFrom(), progressOf(away).GetCanTakeSeatBack(), len(handOf(away)))
	}
	stand := occupants(snap)[2].GetAi()
	if stand == nil || stand.GetDifficulty() != nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG ||
		stand.GetPersonality() == nommiev1.AiPersonality_AI_PERSONALITY_UNSPECIFIED ||
		stand.GetOriginal().GetUserId() != cy.id || stand.GetOriginal().GetDisplayName() != "Cy" {
		t.Errorf("seat 3 holds %v, want the default AI standing in for Cy", occupants(snap)[2])
	}
	snap = step("Cy takes the seat back", func(v int64) (int64, error) {
		return gver(cy, c.TakeSeatBack, &nommiev1.TakeSeatBackRequest{GameId: id, Version: v})
	})
	back := cy.game(id)
	if back.GetViewer().GetSeat() != seat3 || !sameCards(cardSet(handOf(back)), cyHand) {
		t.Errorf("Cy back at the table sees seat %v and hand %v, want seat 3 and the hand held before leaving", back.GetViewer().GetSeat(), handOf(back))
	}
	if occupants(snap)[2].GetHuman().GetUserId() != cy.id {
		t.Errorf("seat 3 holds %v, want Cy", occupants(snap)[2])
	}

	// Bid, ChooseTrump and PlayCard: each taken from what the snapshot offers.
	var played *nommiev1.GameSnapshot
	for range 4 {
		actor, own := tb.toAct(eve.game(id))
		picked := tb.move(actor, own, -1)
		if picked.version != own.GetVersion()+1 || actor.current(id) != picked.version {
			t.Fatalf("a bid answered version %d from %d, GetGame reports %d", picked.version, own.GetVersion(), actor.current(id))
		}
	}
	trumpSnap := eve.game(id)
	if trumpSnap.GetTrumpSelection() == nil {
		t.Fatalf("after four bids the game is in %v, want trump selection", phaseOf(trumpSnap))
	}
	for i, b := range trumpSnap.GetTrumpSelection().GetBids() {
		if b != 0 {
			t.Errorf("seat %d bid %d, but every player bid 0", i+1, b)
		}
	}
	actor, own := tb.toAct(trumpSnap)
	picked := tb.move(actor, own, 0)
	played = eve.game(id)
	if played.GetPlaying() == nil || played.GetPlaying().GetTrump() != picked.trump || played.GetVersion() != picked.version {
		t.Fatalf("after the trump was chosen the game is %v at %d, want playing with trump %v at %d", phaseOf(played), played.GetVersion(), picked.trump, picked.version)
	}
	actor, own = tb.toAct(played)
	picked = tb.move(actor, own, 0)
	played = eve.game(id)
	if got := played.GetPlaying().GetPlays(); len(got) != 1 || cardText(got[0]) != cardText(picked.card) {
		t.Fatalf("the current trick holds %v, want the one card played", got)
	}
	if after := actor.game(id); len(handOf(after)) != 12 || cardSet(handOf(after))[cardText(picked.card)] {
		t.Errorf("after playing, the leader holds %d cards, including the one played: %v", len(handOf(after)), handOf(after))
	}

	// DeleteGame by the host removes the game, in progress, and all it stored.
	before := storedRows(t, g.acc.pool, id)
	for _, table := range []string{"games", "game_seats", "rounds", "bids", "tricks", "plays"} {
		if before[table] == 0 {
			t.Fatalf("a game in progress has no rows in %s: %v", table, before)
		}
	}
	users := countUsers(t, g.acc.pool)
	gok(hana, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: eve.current(id)})
	for table, n := range storedRows(t, g.acc.pool, id) {
		if n != 0 {
			t.Errorf("%d rows of the deleted game remain in %s", n, table)
		}
	}
	if got := countUsers(t, g.acc.pool); got != users {
		t.Errorf("deleting a game left %d users, want %d", got, users)
	}
	for _, p := range []*gamer{hana, bo, eve} {
		_, err := p.get(id)
		refused(t, err, wantNotFound)
	}

	// GetGame, and LeaveGame of the last human of an unstarted game, which
	// deletes it.
	lone := dee
	pregameID, _ := lone.create("")
	res := gok(lone, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: pregameID, Version: 1})
	if !res.GetDeleted() || res.GetVersion() != 0 {
		t.Errorf("the last human leaving an unstarted game answered deleted=%v version=%d, want true and 0", res.GetDeleted(), res.GetVersion())
	}
	_, err := lone.get(pregameID)
	refused(t, err, wantNotFound)
}

func sameCards(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// Seat 1 on the wire is the first seat: in a request, in a snapshot and in an
// error's parameters.
func TestSeatsAreNumberedFromOneOnTheWire(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, bo := g.person("Hana"), g.person("Bo")
	id, _ := hana.create("seats")
	gok(bo, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 1})
	// AddAI takes the third seat: SEAT_3 names it in a request and a snapshot.
	gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: 2,
		Personality: nommiev1.AiPersonality_AI_PERSONALITY_RANDOM, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK})
	snap := hana.game(id)
	if pregameOf(t, snap).GetSeats()[2].GetOccupant().GetAi() == nil {
		t.Fatalf("the AI is not in the third entry of the seats: %v", pregameOf(t, snap).GetSeats())
	}
	seatsAre(t, "free_seats", pregameOf(t, snap).GetFreeSeats(), seat4)

	// In a request: SEAT_1 is the host's own seat, which holds no AI player.
	// In the answer's parameters: the same number.
	_, err := gcall(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: 3, Seat: seat1})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_SEAT_NOT_AI, "seat", "1"))
	_, err = gcall(hana, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: 3, Seat: seat2,
		Personality: nommiev1.AiPersonality_AI_PERSONALITY_RANDOM, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_SEAT_NOT_AI, "seat", "2"))
	_, err = gcall(bo, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 3})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED, "seat", "2"))
	_, err = gcall(hana, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 3})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED, "seat", "1"))
	// SEAT_3 names the AI: removing it works.
	gok(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: 3, Seat: seat3})
	seatsAre(t, "free_seats", pregameOf(t, hana.game(id)).GetFreeSeats(), seat3, seat4)

	// In a started game: four entries by seat, the first being seat 1's, and
	// the first to bid is left of the dealer.
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	snap = tb.seats[0].game(tb.id)
	round := roundOf(snap)
	if want := nommiev1.Seat(int(round.GetDealer())%4 + 1); round.GetToAct() != want {
		t.Errorf("dealer %v, first to act %v, want %v", round.GetDealer(), round.GetToAct(), want)
	}
	if len(round.GetCardsHeld()) != 4 || len(progressOf(snap).GetSeats()) != 4 || len(progressOf(snap).GetTotals()) != 4 {
		t.Errorf("by-seat lists hold %d, %d and %d entries, want 4 each",
			len(round.GetCardsHeld()), len(progressOf(snap).GetSeats()), len(progressOf(snap).GetTotals()))
	}
	for i, p := range tb.seats {
		if got := progressOf(snap).GetSeats()[i].GetHuman().GetUserId(); got != p.id {
			t.Errorf("entry %d of the seats holds user %d, want %s (%d), who joined in that place", i, got, p.name, p.id)
		}
		if got := p.game(tb.id).GetViewer().GetSeat(); got != nommiev1.Seat(i+1) {
			t.Errorf("%s views from %v, want seat %d", p.name, got, i+1)
		}
	}
	// An error names the seat to act with the same numbering.
	other := tb.seats[int(round.GetToAct())%4]
	_, err = gcall(other, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: snap.GetVersion(), Tricks: proto.Int32(0)})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN, "to_act", seatNumber(round.GetToAct())))
}

// A game named by nobody is named after its host; the longest display name
// there is still gives a name within the limit.
func TestTheDefaultGameNameThroughTheAPI(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	longest := g.person(strings.Repeat("é", 20))
	for _, name := range []string{"", "   ", "\t\n "} {
		id, _ := longest.create(name)
		want := strings.Repeat("é", 20) + "'s game"
		if got := longest.game(id).GetName(); got != want {
			t.Errorf("a game created with name %q is named %q, want %q", name, got, want)
		}
	}
	short := g.person("Hana")
	id, _ := short.create("")
	if got := short.game(id).GetName(); got != "Hana's game" {
		t.Errorf("name %q, want \"Hana's game\"", got)
	}
}

// The 40-character limit counts characters, not bytes.
func TestGameNameLimitCountsCharacters(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana := g.person("Hana")
	forty := strings.Repeat("界", 40)
	id, _ := hana.create(" " + forty + " ")
	if got := hana.game(id).GetName(); got != forty {
		t.Errorf("a name of 40 characters (120 bytes) was stored as %q", got)
	}
	for _, name := range []string{strings.Repeat("界", 41), strings.Repeat("a", 41)} {
		_, err := gcall(hana, g.client.CreateGame, &nommiev1.CreateGameRequest{Name: name})
		refused(t, err, wantInvalid("name"))
	}
}

// A client with Connect's defaults, as a browser's is, accepts gzip: the
// answer comes compressed and holds the same game. The client of every other
// game test asks for no compression.
func TestACompressedAnswerReadsTheSame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	ann := tb.seats[0]
	want := ann.game(tb.id)

	hc := &http.Client{}
	t.Cleanup(hc.CloseIdleConnections)
	req := connect.NewRequest(&nommiev1.GetGameRequest{GameId: tb.id})
	req.Header().Set("Cookie", sessionCookie+"="+ann.token)
	res, err := nommiev1connect.NewGameServiceClient(hc, g.base).GetGame(t.Context(), req)
	if err != nil {
		t.Fatalf("GetGame with a client that accepts gzip: %v", err)
	}
	if got := res.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("the answer's Content-Encoding is %q, want gzip", got)
	}
	if !proto.Equal(res.Msg.GetGame(), want) {
		t.Errorf("the compressed answer holds\n%v\nwant\n%v", res.Msg.GetGame(), want)
	}
}
