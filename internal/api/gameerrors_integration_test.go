//go:build integration

package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// gameAction is one action of GameService on an existing game: it carries the
// game and the version it was based on. Adding an action to the service adds
// one line to gameActions, or the completeness test fails.
type gameAction struct {
	name string
	call func(p *gamer, id, version int64) error
}

// gameActions lists every action on an existing game, each with request
// fields that are valid in themselves, so that it is refused for the reason
// under test and no other. victim is whom RemovePlayer names.
func (g *gameEnv) gameActions(victim int64) []gameAction {
	c := g.client
	random := pRandom
	strong := nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG
	return []gameAction{
		{"DeleteGame", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.DeleteGame, &nommiev1.DeleteGameRequest{GameId: id, Version: v})
			return err
		}},
		{"RenameGame", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.RenameGame, &nommiev1.RenameGameRequest{GameId: id, Version: v, Name: "Renamed"})
			return err
		}},
		{"JoinGame", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})
			return err
		}},
		{"TakeAISeat", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.TakeAISeat, &nommiev1.TakeAISeatRequest{GameId: id, Version: v})
			return err
		}},
		{"LeaveGame", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.LeaveGame, &nommiev1.LeaveGameRequest{GameId: id, Version: v})
			return err
		}},
		{"TakeSeatBack", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.TakeSeatBack, &nommiev1.TakeSeatBackRequest{GameId: id, Version: v})
			return err
		}},
		{"SetReady", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: v, Ready: true})
			return err
		}},
		{"AddAI", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: random, Difficulty: strong})
			return err
		}},
		{"RemoveAI", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v, Seat: nommiev1.Seat_SEAT_3})
			return err
		}},
		{"ChangeAI", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: v, Seat: nommiev1.Seat_SEAT_3, Personality: random, Difficulty: strong})
			return err
		}},
		{"RemovePlayer", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: victim})
			return err
		}},
		{"StartGame", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.StartGame, &nommiev1.StartGameRequest{GameId: id, Version: v})
			return err
		}},
		{"Bid", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.Bid, &nommiev1.BidRequest{GameId: id, Version: v, Tricks: proto.Int32(1)})
			return err
		}},
		{"ChooseTrump", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: id, Version: v, Trump: nommiev1.Trump_TRUMP_SPADES})
			return err
		}},
		{"PlayCard", func(p *gamer, id, v int64) error {
			_, err := gcall(p, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v,
				Card: &nommiev1.Card{Rank: nommiev1.Rank_RANK_ACE, Suit: nommiev1.Suit_SUIT_SPADES}})
			return err
		}},
	}
}

func gameServiceDescriptor() protoreflect.ServiceDescriptor {
	return nommiev1.File_nommie_v1_game_service_proto.Services().ByName("GameService")
}

// Every call of the service is either one of the five that carry no version
// or has a line in the table of actions.
func TestEveryActionOfTheServiceIsInTheTable(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	listed := map[string]bool{"CreateGame": true, "GetGame": true, "WatchGame": true, "ListAIPlayers": true, "EnterGame": true}
	for _, a := range g.gameActions(0) {
		if listed[a.name] {
			t.Errorf("%s is listed twice", a.name)
		}
		listed[a.name] = true
	}
	methods := gameServiceDescriptor().Methods()
	for i := range methods.Len() {
		if name := string(methods.Get(i).Name()); !listed[name] {
			t.Errorf("%s is a call of GameService and has no line in gameActions", name)
		}
	}
	if len(listed) != methods.Len() {
		t.Errorf("the table lists %d calls, the service has %d", len(listed), methods.Len())
	}
}

// Every refusal of a stale version, a missing version and a missing game, for
// every action.
func TestVersionsOfEveryAction(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana, bo, eve := g.person("Hana"), g.person("Bo"), g.person("Eve")
	id, _ := hana.create("table")
	gok(bo, g.client.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 1})
	gok(hana, g.client.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: 2,
		Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG})
	current := hana.current(id)
	if current != 3 {
		t.Fatalf("version %d, want 3", current)
	}
	before := hana.game(id)
	for _, a := range g.gameActions(bo.id) {
		for _, who := range []*gamer{hana, eve} {
			// A version that is not the game's: the game has moved on.
			refused(t, a.call(who, id, current-1), wantConflict(current-1, current))
			// No version at all.
			refused(t, a.call(who, id, 0), wantInvalid("version"))
			hana.unchanged(id, before)
		}
		// No game has the id.
		refused(t, a.call(hana, missingGameID, 1), wantNotFound)
	}
	_, err := hana.get(missingGameID)
	refused(t, err, wantNotFound)
}

// A repeat of an action that landed is refused; one that changed nothing
// leaves the version, and may be repeated.
func TestARepeatedActionIsRefusedAndAnEmptyOneKeepsTheVersion(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, bo := g.person("Hana"), g.person("Bo")
	id, v := hana.create("table")
	gok(bo, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: v})

	// The first attempt landed.
	add := &nommiev1.AddAIRequest{GameId: id, Version: 2,
		Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM}
	if got := gok(hana, c.AddAI, add).GetVersion(); got != 3 {
		t.Fatalf("AddAI answered version %d, want 3", got)
	}
	after := hana.game(id)
	_, err := gcall(hana, c.AddAI, add)
	refused(t, err, wantConflict(2, 3))
	hana.unchanged(id, after)
	if seats := pregameOf(t, after).GetSeats(); !isFree(seats[3].GetOccupant()) {
		t.Errorf("a repeat of AddAI filled a second seat: %v", seats)
	}

	// Marking ready when already ready changes nothing: the version stays,
	// and the same request again is as good as the first.
	ready := &nommiev1.SetReadyRequest{GameId: id, Version: 3, Ready: true}
	if got := gok(bo, c.SetReady, ready).GetVersion(); got != 4 {
		t.Fatalf("SetReady answered version %d, want 4", got)
	}
	again := &nommiev1.SetReadyRequest{GameId: id, Version: 4, Ready: true}
	for range 2 {
		if got := gok(bo, c.SetReady, again).GetVersion(); got != 4 {
			t.Errorf("SetReady when already ready answered version %d, want it unchanged at 4", got)
		}
	}
	if got := hana.current(id); got != 4 {
		t.Errorf("the game is at version %d, want 4", got)
	}
	// The first of these, repeated now that the game has moved on, is refused.
	_, err = gcall(bo, c.SetReady, ready)
	refused(t, err, wantConflict(3, 4))
}

// Each refusal the pregame and the table can cause, with its code, Connect code
// and parameters.
func TestRefusalsOfThePregame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana, bo, eve := g.person("Hana"), g.person("Bo"), g.person("Eve")
	id, _ := hana.create("table")
	gok(bo, c.JoinGame, &nommiev1.JoinGameRequest{GameId: id, Version: 1})
	gok(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: 2,
		Personality: pRandom, Difficulty: nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG})
	// Hana (seat 1, host), Bo (seat 2), an AI player (seat 3), and seat 4 free.
	before := hana.game(id)
	v := before.GetVersion()
	actions := map[string]gameAction{}
	for _, a := range g.gameActions(eve.id) {
		actions[a.name] = a
	}

	// An AI player's seat is taken only when no seat is free.
	refused(t, actions["TakeAISeat"].call(eve, id, v), wantRule(nommiev1.ErrorCode_ERROR_CODE_FREE_SEAT_AVAILABLE))
	// Only the host may: Bo is seated, and names a person who is seated too.
	for _, a := range g.gameActions(hana.id) {
		switch a.name {
		case "AddAI", "RemoveAI", "ChangeAI", "RemovePlayer", "StartGame", "DeleteGame":
			refused(t, a.call(bo, id, v), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_HOST))
		}
	}
	// The host cannot remove themselves.
	_, err := gcall(hana, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: hana.id})
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_CANNOT_REMOVE_SELF))
	// Someone with no seat: the caller, or the person named.
	notSeated := wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED, "user_id", strconv.FormatInt(eve.id, 10))
	refused(t, actions["SetReady"].call(eve, id, v), notSeated)
	refused(t, actions["LeaveGame"].call(eve, id, v), notSeated)
	refused(t, actions["RemovePlayer"].call(hana, id, v), notSeated)
	// A request that names nobody is malformed, and is not read as naming a
	// person with no seat.
	for _, nobody := range []int64{0, -1} {
		_, err := gcall(hana, c.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: nobody})
		refused(t, err, wantInvalid("user_id"))
	}
	// The game may not start while a seat is free or someone is not ready.
	refused(t, actions["StartGame"].call(hana, id, v), wantRule(nommiev1.ErrorCode_ERROR_CODE_CANNOT_START))
	gok(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v, Seat: nommiev1.Seat_SEAT_3})
	gok(hana, c.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: hana.current(id), Ready: true})
	refused(t, actions["StartGame"].call(hana, id, hana.current(id)), wantRule(nommiev1.ErrorCode_ERROR_CODE_CANNOT_START))
	// A move of the card game does not belong to an unstarted game.
	refused(t, actions["Bid"].call(hana, id, hana.current(id)),
		wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_BIDDING.String(), "actual", nommiev1.Phase_PHASE_PREGAME.String()))
	refused(t, actions["PlayCard"].call(hana, id, hana.current(id)),
		wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_PLAYING.String(), "actual", nommiev1.Phase_PHASE_PREGAME.String()))
	refused(t, actions["ChooseTrump"].call(hana, id, hana.current(id)),
		wantRule(nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
			"expected", nommiev1.Phase_PHASE_TRUMP_SELECTION.String(), "actual", nommiev1.Phase_PHASE_PREGAME.String()))
}

// No seat can be taken in an unstarted game of four people.
func TestAFullPregameCannotBeJoined(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	id, people := g.fullPregame("Ann", "Ben", "Cat", "Don")
	eve := g.person("Eve")
	actions := map[string]gameAction{}
	for _, a := range g.gameActions(eve.id) {
		actions[a.name] = a
	}
	v := people[0].current(id)
	if got := pregameOf(t, eve.game(id)).GetJoin(); got != nommiev1.JoinOption_JOIN_OPTION_FULL {
		t.Errorf("join is %v for an unstarted game of four humans, want FULL", got)
	}
	refused(t, actions["JoinGame"].call(eve, id, v), wantRule(nommiev1.ErrorCode_ERROR_CODE_GAME_FULL))
	refused(t, actions["TakeAISeat"].call(eve, id, v), wantRule(nommiev1.ErrorCode_ERROR_CODE_GAME_FULL))
	people[0].unchanged(id, people[0].game(id))
}

// A player who is not seated at a started game cannot move, and cannot take
// back a seat they never left.
func TestRefusalsToThoseWithoutASeatInAStartedGame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	eve := g.person("Eve")
	actions := map[string]gameAction{}
	for _, a := range g.gameActions(eve.id) {
		actions[a.name] = a
	}
	own := tb.seats[0].game(tb.id)
	v := own.GetVersion()
	refused(t, actions["Bid"].call(eve, tb.id, v), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED, "user_id", strconv.FormatInt(eve.id, 10)))

	// Neither caller has a seat of theirs that an AI is playing: one never
	// sat, the other still sits.
	err := actions["TakeSeatBack"].call(eve, tb.id, v)
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_NO_SEAT_TO_TAKE_BACK))
	err = actions["TakeSeatBack"].call(tb.seats[0], tb.id, v)
	refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED, "seat", "1"))
	tb.seats[0].unchanged(tb.id, own)
}

// SetReady with false takes the caller's flag down; with false when already
// down it changes nothing.
func TestSetReadyFalse(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	id, people := g.fullPregame("Ann", "Ben")
	ben := people[1]
	set := func(on bool) int64 {
		return gok(ben, c.SetReady, &nommiev1.SetReadyRequest{GameId: id, Version: ben.current(id), Ready: on}).GetVersion()
	}
	v := set(true)
	if l := pregameOf(t, ben.game(id)); !l.GetSeats()[1].GetReady() {
		t.Fatal("Ben is not ready after marking ready")
	}
	if got := set(false); got != v+1 {
		t.Errorf("SetReady false answered version %d, want %d", got, v+1)
	}
	snap := ben.game(id)
	l := pregameOf(t, snap)
	if snap.GetVersion() != v+1 || l.GetSeats()[1].GetReady() {
		t.Errorf("after SetReady false: version %d, ready %v", snap.GetVersion(), l.GetSeats()[1].GetReady())
	}
	if !slices.Contains(l.GetNotReadySeats(), seat2) {
		t.Errorf("not_ready_seats %v lacks SEAT_2", l.GetNotReadySeats())
	}
	if got := set(false); got != v+1 {
		t.Errorf("SetReady false when not ready answered version %d, want it unchanged at %d", got, v+1)
	}
	ben.unchanged(id, snap)
}

// leaving a game that has another human is not the end of it.
func TestLeavingTellsWhoseLeaveDeletesTheGame(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	for _, p := range tb.seats {
		if progressOf(p.game(tb.id)).GetLeaveDeletesGame() {
			t.Errorf("%s is told that leaving deletes the game with four humans playing", p.name)
		}
	}
	for _, p := range tb.seats[1:] {
		left := gok(p, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: p.current(tb.id)})
		if left.GetDeleted() {
			t.Error("a leave deleted a game that still has humans")
		}
	}
	if !progressOf(tb.seats[0].game(tb.id)).GetLeaveDeletesGame() {
		t.Error("the last human playing is not told that leaving deletes the game")
	}
}

// ---- what a request must hold ----

// post sends a request as JSON, the other encoding the server accepts, and
// returns the code and the ErrorDetail of its answer.
func (g *gameEnv) postJSON(t *testing.T, p *gamer, procedure string, body []byte) (string, *nommiev1.ErrorDetail) {
	t.Helper()
	res, out := post(t, g.base+"/"+procedure, "application/json", body,
		http.Header{"Cookie": {sessionCookie + "=" + p.token}})
	var answer struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details []struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"details"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("%s: HTTP %d, body %q: %v", procedure, res.StatusCode, out, err)
	}
	if len(answer.Details) != 1 {
		t.Fatalf("%s: HTTP %d, %d details in %q, want one", procedure, res.StatusCode, len(answer.Details), out)
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(answer.Details[0].Value, "="))
	if err != nil {
		t.Fatal(err)
	}
	detail := &nommiev1.ErrorDetail{}
	if err := proto.Unmarshal(raw, detail); err != nil {
		t.Fatal(err)
	}
	return answer.Code, detail
}

// enumPaths lists the path of every enum a message holds, at any depth.
func enumPaths(md protoreflect.MessageDescriptor, prefix string, depth int) []string {
	var out []string
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		path := prefix + string(f.Name())
		switch {
		case f.IsMap():
		case f.Kind() == protoreflect.EnumKind:
			out = append(out, path)
		case f.Message() != nil && depth < 8:
			out = append(out, enumPaths(f.Message(), path+".", depth+1)...)
		}
	}
	return out
}

// fillValid sets every enum to a defined, specified value, and the game and
// version to those given.
func fillValid(m protoreflect.Message, id, version int64, depth int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		switch {
		case f.IsMap() || f.IsList():
		case f.Kind() == protoreflect.EnumKind:
			m.Set(f, protoreflect.ValueOfEnum(f.Enum().Values().Get(1).Number()))
		case f.Message() != nil && depth < 8:
			fillValid(m.Mutable(f).Message(), id, version, depth+1)
		case f.Name() == "game_id":
			m.Set(f, protoreflect.ValueOfInt64(id))
		case f.Name() == "version":
			m.Set(f, protoreflect.ValueOfInt64(version))
		}
	}
}

func setEnum(m protoreflect.Message, path string, number protoreflect.EnumNumber) {
	parts := strings.Split(path, ".")
	for _, part := range parts[:len(parts)-1] {
		m = m.Mutable(m.Descriptor().Fields().ByName(protoreflect.Name(part))).Message()
	}
	m.Set(m.Descriptor().Fields().ByName(protoreflect.Name(parts[len(parts)-1])), protoreflect.ValueOfEnum(number))
}

// In every request message of the service that holds an enum, at any depth, an
// unspecified value and a number the enum does not define are each refused
// with the field's path, and the game does not change.
func TestEveryEnumOfEveryRequestIsRefusedWhenUnspecifiedOrUndefined(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana := g.person("Hana")
	id, version := hana.create("table")
	before := hana.game(id)

	methods := gameServiceDescriptor().Methods()
	checked := 0
	for i := range methods.Len() {
		method := methods.Get(i)
		for _, path := range enumPaths(method.Input(), "", 0) {
			for name, number := range map[string]protoreflect.EnumNumber{"unspecified": 0, "undefined": 99} {
				t.Run(string(method.Name())+"/"+path+"/"+name, func(t *testing.T) {
					m := dynamicpb.NewMessage(method.Input())
					fillValid(m.ProtoReflect(), id, version, 0)
					setEnum(m.ProtoReflect(), path, number)
					body, err := protojson.Marshal(m)
					if err != nil {
						t.Fatal(err)
					}
					code, detail := g.postJSON(t, hana, "nommie.v1.GameService/"+string(method.Name()), body)
					if code != "invalid_argument" || detail.GetCode() != nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR ||
						detail.GetParams()[api.FieldParam] != path || len(detail.GetParams()) != 1 {
						t.Errorf("body %s: answered %s with %v, want invalid_argument, VALIDATION_ERROR for %s", body, code, detail, path)
					}
					hana.unchanged(id, before)
				})
				checked++
			}
		}
	}
	// AddAI, RemoveAI, ChangeAI, ChooseTrump and PlayCard hold enums.
	if checked < 10 {
		t.Errorf("only %d enum cases were found in the service's requests", checked)
	}
}

func TestEnumsInRequestsAreRefusedByPath(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	hana := g.person("Hana")
	id, v := hana.create("table")
	before := hana.game(id)
	card := func(r nommiev1.Rank, s nommiev1.Suit) *nommiev1.Card { return &nommiev1.Card{Rank: r, Suit: s} }
	random, strong := pRandom, nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG

	cases := []struct {
		name string
		err  error
		want string
	}{
		{"a PlayCard with no card", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v}), "card.rank"},
		{"a card with no rank", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v, Card: card(0, nommiev1.Suit_SUIT_HEARTS)}), "card.rank"},
		{"a card with no suit", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v, Card: card(nommiev1.Rank_RANK_ACE, 0)}), "card.suit"},
		{"a rank between the defined ones", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v, Card: card(1, nommiev1.Suit_SUIT_HEARTS)}), "card.rank"},
		{"a rank above the ace", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v, Card: card(15, nommiev1.Suit_SUIT_HEARTS)}), "card.rank"},
		{"a suit that is not defined", call1(hana, c.PlayCard, &nommiev1.PlayCardRequest{GameId: id, Version: v, Card: card(nommiev1.Rank_RANK_ACE, 5)}), "card.suit"},
		{"no trump", call1(hana, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: id, Version: v}), "trump"},
		{"a trump that is not defined", call1(hana, c.ChooseTrump, &nommiev1.ChooseTrumpRequest{GameId: id, Version: v, Trump: 6}), "trump"},
		{"no seat to remove", call1(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v}), "seat"},
		{"a fifth seat", call1(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: id, Version: v, Seat: 5}), "seat"},
		{"no seat to change", call1(hana, c.ChangeAI, &nommiev1.ChangeAIRequest{GameId: id, Version: v, Personality: random, Difficulty: strong}), "seat"},
		{"no personality", call1(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Difficulty: strong}), "personality"},
		{"no difficulty", call1(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: random}), "difficulty"},
		{"a difficulty that is not defined", call1(hana, c.AddAI, &nommiev1.AddAIRequest{GameId: id, Version: v, Personality: random, Difficulty: 9}), "difficulty"},
		// The request is refused before the handler runs: a missing game is
		// not looked for.
		{"an enum left out in a call on no game", call1(hana, c.RemoveAI, &nommiev1.RemoveAIRequest{GameId: missingGameID, Version: 1}), "seat"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refused(t, tc.err, wantInvalid(tc.want))
		})
	}
	hana.unchanged(id, before)
}

// call1 makes a call and returns only its error.
func call1[Req, Res any](p *gamer, rpc func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), msg *Req) error {
	_, err := gcall(p, rpc, msg)
	return err
}

// A bid of 0 is a real bid; a request with no number is refused.
func TestABidOfZeroIsABidAndNoNumberIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	c := g.client
	tb := g.startedTable("Ann", "Ben", "Cat", "Don")
	actor, own := tb.toAct(tb.seats[0].game(tb.id))
	version := own.GetVersion()

	_, err := gcall(actor, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: version})
	refused(t, err, wantInvalid("tricks"))
	actor.unchanged(tb.id, own)

	got := gok(actor, c.Bid, &nommiev1.BidRequest{GameId: tb.id, Version: version, Tricks: proto.Int32(0)})
	if got.GetVersion() != version+1 {
		t.Fatalf("a bid of 0 answered version %d, want %d", got.GetVersion(), version+1)
	}
	bids := actor.game(tb.id).GetBidding().GetBids()
	if len(bids) != 1 || bids[0].GetSeat() != own.GetViewer().GetSeat() || bids[0].GetTricks() != 0 {
		t.Errorf("the bids are %v, want seat %v's bid of 0", bids, own.GetViewer().GetSeat())
	}
}

// ---- who may call, and how often ----

// Every unary call of every service is refused to a caller with no session, and
// to one whose session the server does not know. The streams are covered where
// a session ends (sessionend_integration_test.go).
func TestEveryUnaryCallNeedsASignedInUser(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	calls := 0
	protoregistry.GlobalFiles.RangeFilesByPackage("nommie.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			methods := file.Services().Get(i).Methods()
			for j := range methods.Len() {
				method := methods.Get(j)
				if method.IsStreamingServer() {
					continue
				}
				calls++
				procedure := string(method.Parent().FullName()) + "/" + string(method.Name())
				for _, token := range []string{"", "not-a-session"} {
					code, detail := g.postJSON(t, &gamer{token: token}, procedure, []byte("{}"))
					if code != "unauthenticated" || detail.GetCode() != nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED {
						t.Errorf("%s with the session %q: answered %s with %v, want unauthenticated", procedure, token, code, detail)
					}
				}
			}
		}
		return true
	})
	if calls < 25 {
		t.Errorf("only %d calls were found in the services", calls)
	}
}

func TestGameCallsOverTheLimitAreRateLimited(t *testing.T) {
	t.Parallel()
	g := newGameEnvLimited(t, api.Limits{Calls: slow(2), SignIn: gameLimit, StreamsPerUser: manyStreams, StreamsPerAddress: manyStreams})
	hana := g.person("Hana")
	id, _ := hana.create("table")
	hana.game(id)
	_, err := hana.get(id)
	params := refusedWith(t, err, connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED)
	// The next call is allowed an hour after the burst: whole seconds, rounded
	// up, at least 1.
	wait, perr := strconv.Atoi(params[api.RetryAfterParam])
	if perr != nil || wait < 1 || wait > 3600 || len(params) != 1 {
		t.Errorf("parameters %v, want retry_after as whole seconds between 1 and 3600", params)
	}
}

func TestGameCallsWhenTheSessionCannotBeLookedUp(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	hana := g.person("Hana")
	id, _ := hana.create("table")
	g.acc.pool.Close()
	_, err := hana.get(id)
	refused(t, err, failure{connect.CodeUnavailable, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE, nil})
}

// ---- every action, refused to those with no seat ----

// Every action of the service, called by someone with no seat and by someone
// merely viewing, is refused, and the game does not change. Adding an action to
// the service adds one line to gameActions.
func TestEveryActionIsRefusedToThoseWithNoSeat(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)

	situations := []struct {
		name  string
		setup func() (int64, *gamer)
	}{
		{"an unstarted game of four people", func() (int64, *gamer) {
			id, people := g.fullPregame("Ann", "Ben", "Cat", "Don")
			return id, people[0]
		}},
		{"a game being bid", func() (int64, *gamer) {
			tb := g.startedTable("Eli", "Fay", "Gus", "Ida")
			return tb.id, tb.seats[0]
		}},
	}
	for _, s := range situations {
		t.Run(s.name, func(t *testing.T) {
			id, host := s.setup()
			stranger := g.person("Stranger")
			viewer := g.person("Viewer")
			viewer.game(id) // viewing the game does not give a seat
			for who, p := range map[string]*gamer{"a stranger": stranger, "someone viewing": viewer} {
				for _, a := range g.gameActions(host.id) {
					before := host.game(id)
					err := a.call(p, id, before.GetVersion())
					if err == nil {
						t.Errorf("%s: %s by %s succeeded", s.name, a.name, who)
						continue
					}
					refusedAny(t, err)
					host.unchanged(id, before)
				}
			}
		})
	}
}
