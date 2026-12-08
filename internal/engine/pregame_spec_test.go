package engine_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of the pregame against the rules of the table. Every expected value
// comes from those rules, not from the code.

// lsT is what both *testing.T and *rapid.T offer to the helpers.
type lsT interface {
	Helper()
	Fatalf(format string, args ...any)
}

func lsSeed() engine.Seed { return engine.Seed{9, 8, 7, 6} }

func lsAI(personality, difficulty string) engine.AI {
	return engine.AI{Personality: personality, Difficulty: difficulty}
}

func lsNew(t lsT, host engine.PlayerID) engine.Pregame {
	t.Helper()
	l, err := engine.NewPregame(lsSeed(), host)
	if err != nil {
		t.Fatalf("NewPregame(%d): %v", host, err)
	}
	return l
}

// lsDo applies an action that must be accepted and leaves the game in its
// pregame.
func lsDo(t lsT, l engine.Pregame, player engine.PlayerID, action engine.TableAction) (engine.Pregame, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(l, player, action)
	if err != nil {
		t.Fatalf("player %d, %#v: %v", player, action, err)
	}
	after, ok := next.(engine.Pregame)
	if !ok {
		t.Fatalf("player %d, %#v: state is %T, want a Pregame", player, action, next)
	}
	return after, events
}

func lsJoin(t lsT, l engine.Pregame, players ...engine.PlayerID) engine.Pregame {
	t.Helper()
	for _, p := range players {
		l, _ = lsDo(t, l, p, engine.Join{})
	}
	return l
}

// lsRefused requires a refusal: a RuleError, no state and no events.
func lsRefused(t lsT, state engine.State, player engine.PlayerID, action engine.TableAction) error {
	t.Helper()
	next, events, err := engine.ApplyTable(state, player, action)
	if err == nil {
		t.Fatalf("player %d, %#v was accepted", player, action)
	}
	if _, ok := errors.AsType[engine.RuleError](err); !ok {
		t.Fatalf("player %d, %#v: error %T is not a RuleError", player, action, err)
	}
	if next != nil || events != nil {
		t.Fatalf("player %d, %#v refused but returned %v, %v", player, action, next, events)
	}
	return err
}

func lsHas(events []engine.Event, want engine.Event) bool {
	return slices.Contains(events, want)
}

func lsSeatOf(l engine.Pregame, player engine.PlayerID) (engine.Seat, bool) {
	for i, o := range l.Seats {
		if h, ok := o.(engine.Human); ok && h.Player == player {
			return engine.Seat(i), true
		}
	}
	return 0, false
}

func lsView(t lsT, l engine.Pregame, viewer engine.Viewer) engine.PregameView {
	t.Helper()
	v, ok := engine.ViewFor(l, viewer).(engine.PregameView)
	if !ok {
		t.Fatalf("view of an unstarted game is %T, want a PregameView", engine.ViewFor(l, viewer))
	}
	return v
}

// An unstarted game's creator is its host and sits in seat 0, not ready.
func TestPregameSpecCreatorIsHostInSeatZero(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 7)
	if l.Host != 7 {
		t.Errorf("Host = %d, want 7", l.Host)
	}
	if h, ok := l.Seats[0].(engine.Human); !ok || h.Player != 7 {
		t.Errorf("seat 0 = %v, want the creator", l.Seats[0])
	}
	for i := 1; i < engine.Seats; i++ {
		if l.Seats[i] != nil {
			t.Errorf("seat %d = %v, want free", i, l.Seats[i])
		}
	}
	if l.Ready != [engine.Seats]bool{} {
		t.Errorf("Ready = %v, want none", l.Ready)
	}
	if seat, ok := engine.SeatOf(l, 7); !ok || seat != 0 {
		t.Errorf("SeatOf(creator) = %d, %v", seat, ok)
	}
	if l.Empty() || l.Phase() != engine.PhasePregame {
		t.Errorf("Empty = %v, Phase = %v", l.Empty(), l.Phase())
	}
	if _, ok := engine.SeatOf(l, 8); ok {
		t.Error("a stranger has a seat")
	}
}

// A joining player takes the lowest free seat, including a seat freed
// by someone who left.
func TestPregameSpecJoinTakesLowestFreeSeat(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3)
	for p, want := range map[engine.PlayerID]engine.Seat{2: 1, 3: 2} {
		if seat, _ := engine.SeatOf(l, p); seat != want {
			t.Errorf("player %d in seat %d, want %d", p, seat, want)
		}
	}
	l, _ = lsDo(t, l, 2, engine.Leave{})
	l, events := lsDo(t, l, 4, engine.Join{})
	if seat, _ := engine.SeatOf(l, 4); seat != 1 {
		t.Errorf("player 4 in seat %d, want the freed seat 1", seat)
	}
	if !lsHas(events, engine.PlayerJoined{Player: 4, Seat: 1}) {
		t.Errorf("events %v lack PlayerJoined for player 4 in seat 1", events)
	}
}

// Join is refused for a seated player and for a full table.
func TestPregameSpecJoinRefusals(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	if err := lsRefused(t, l, 2, engine.Join{}); !errors.As(err, new(engine.AlreadySeatedError)) {
		t.Errorf("seated player's Join gave %T", err)
	}
	if err := lsRefused(t, l, 1, engine.TakeAISeat{}); !errors.As(err, new(engine.AlreadySeatedError)) {
		t.Errorf("seated player's TakeAISeat gave %T", err)
	}
	l = lsJoin(t, l, 3, 4)
	if err := lsRefused(t, l, 5, engine.Join{}); !errors.As(err, new(engine.GameFullError)) {
		t.Errorf("Join to a table of four humans gave %T", err)
	}
	if err := lsRefused(t, l, 5, engine.TakeAISeat{}); !errors.As(err, new(engine.GameFullError)) {
		t.Errorf("TakeAISeat at a table of four humans gave %T", err)
	}
}

// The host's AI goes in the lowest free seat and the event says so.
func TestPregameSpecAddAIUsesLowestFreeSeat(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, events := lsDo(t, l, 1, engine.AddAI{AI: lsAI("p", "d")})
	if l.Seats[2] != engine.Occupant(lsAI("p", "d")) {
		t.Errorf("seat 2 = %v, want the AI", l.Seats[2])
	}
	if !lsHas(events, engine.AIAdded{Seat: 2, AI: lsAI("p", "d")}) {
		t.Errorf("events %v lack AIAdded", events)
	}
	l, _ = lsDo(t, l, 1, engine.AddAI{})
	if !reflect.DeepEqual(l.Seats[3], engine.Occupant(engine.AI{})) {
		t.Errorf("seat 3 = %v, want an AI", l.Seats[3])
	}
	if err := lsRefused(t, l, 1, engine.AddAI{}); !errors.As(err, new(engine.GameFullError)) {
		t.Errorf("AddAI to a full table gave %T", err)
	}
}

// Taking an AI's seat is allowed only when no seat is free, and takes the
// lowest-seated AI's seat.
func TestPregameSpecTakeAISeat(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("a", "x")}) // seat 1
	l = lsJoin(t, l, 2)                                    // seat 2
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("b", "y")}) // seat 3
	// Seats 1 and 3 hold AIs; free the first and refill it with a human so
	// that the lowest AI is not in the lowest AI-capable seat.
	l, _ = lsDo(t, l, 1, engine.RemoveAI{Seat: 1})
	if err := lsRefused(t, l, 5, engine.TakeAISeat{}); !errors.As(err, new(engine.FreeSeatAvailableError)) {
		t.Errorf("TakeAISeat with a free seat gave %T", err)
	}
	l = lsJoin(t, l, 3) // seat 1
	l, events := lsDo(t, l, 4, engine.TakeAISeat{})
	if seat, _ := engine.SeatOf(l, 4); seat != 3 {
		t.Errorf("player 4 in seat %d, want the AI's seat 3", seat)
	}
	if !lsHas(events, engine.PlayerJoined{Player: 4, Seat: 3, ReplacedAI: true}) {
		t.Errorf("events %v lack PlayerJoined with ReplacedAI", events)
	}
	if err := lsRefused(t, l, 5, engine.TakeAISeat{}); !errors.As(err, new(engine.GameFullError)) {
		t.Errorf("TakeAISeat with no AI gave %T", err)
	}
}

// With two AIs the lower seat goes first.
func TestPregameSpecTakeAISeatTakesLowestAI(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	for range 3 {
		l, _ = lsDo(t, l, 1, engine.AddAI{})
	}
	l, _ = lsDo(t, l, 2, engine.TakeAISeat{})
	l, _ = lsDo(t, l, 1, engine.RemoveAI{Seat: 3})
	l = lsJoin(t, l, 3) // seat 3 again
	l, _ = lsDo(t, l, 4, engine.TakeAISeat{})
	if s2, _ := engine.SeatOf(l, 2); s2 != 1 {
		t.Errorf("player 2 in seat %d, want 1", s2)
	}
	if s4, _ := engine.SeatOf(l, 4); s4 != 2 {
		t.Errorf("player 4 in seat %d, want 2", s4)
	}
}

// Leaving frees the seat; a player with no seat cannot leave.
func TestPregameSpecLeave(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3)
	l, events := lsDo(t, l, 2, engine.Leave{})
	if l.Seats[1] != nil {
		t.Errorf("seat 1 = %v, want free", l.Seats[1])
	}
	if !lsHas(events, engine.PlayerLeft{Player: 2, Seat: 1}) {
		t.Errorf("events %v lack PlayerLeft", events)
	}
	if l.Host != 1 {
		t.Errorf("Host = %d after a non-host left, want 1", l.Host)
	}
	if err := lsRefused(t, l, 2, engine.Leave{}); !errors.As(err, new(engine.NotSeatedError)) {
		t.Errorf("Leave without a seat gave %T", err)
	}
	if err := lsRefused(t, l, 2, engine.SetReady{Ready: true}); !errors.As(err, new(engine.NotSeatedError)) {
		t.Errorf("SetReady without a seat gave %T", err)
	}
}

// Only the host may add, remove or change an AI, remove a player or start the
// game.
func TestPregameSpecOnlyHostMayManageTable(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("a", "b")}) // seat 2
	actions := []engine.TableAction{
		engine.AddAI{},
		engine.RemoveAI{Seat: 2},
		engine.ChangeAI{Seat: 2, AI: lsAI("c", "d")},
		engine.RemovePlayer{Player: 1},
		engine.StartGame{},
	}
	for _, a := range actions {
		if err := lsRefused(t, l, 2, a); !errors.As(err, new(engine.NotHostError)) {
			t.Errorf("seated non-host's %#v gave %T", a, err)
		}
		_ = lsRefused(t, l, 9, a) // a stranger is no host either
	}
}

// The host cannot remove themself; they leave instead. Removing
// someone with no seat is refused.
func TestPregameSpecHostCannotRemoveSelf(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	if err := lsRefused(t, l, 1, engine.RemovePlayer{Player: 1}); !errors.As(err, new(engine.CannotRemoveSelfError)) {
		t.Errorf("host removing self gave %T", err)
	}
	if err := lsRefused(t, l, 1, engine.RemovePlayer{Player: 9}); !errors.As(err, new(engine.NotSeatedError)) {
		t.Errorf("removing a stranger gave %T", err)
	}
	l, _ = lsDo(t, l, 1, engine.Leave{})
	if l.Host != 2 {
		t.Errorf("Host = %d after the host left, want 2", l.Host)
	}
}

// RemoveAI and ChangeAI refuse a seat that holds no AI, including a seat
// number outside the table.
func TestPregameSpecAIActionsNeedAnAI(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	for _, seat := range []engine.Seat{0, 1, 3, 4, 200} {
		if err := lsRefused(t, l, 1, engine.RemoveAI{Seat: seat}); !errors.As(err, new(engine.SeatNotAIError)) {
			t.Errorf("RemoveAI seat %d gave %T", seat, err)
		}
		if err := lsRefused(t, l, 1, engine.ChangeAI{Seat: seat}); !errors.As(err, new(engine.SeatNotAIError)) {
			t.Errorf("ChangeAI seat %d gave %T", seat, err)
		}
	}
}

// The engine does not interpret an AI's labels: any text is kept as given and
// a change to either label is a change.
func TestPregameSpecAILabelsAreOpaque(t *testing.T) {
	t.Parallel()
	odd := lsAI("no such personality \u2603", "")
	l, _ := lsDo(t, lsNew(t, 1), 1, engine.AddAI{AI: odd})
	if l.Seats[1] != engine.Occupant(odd) {
		t.Errorf("seat 1 = %v, want %v", l.Seats[1], odd)
	}
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	l2, events := lsDo(t, l, 1, engine.ChangeAI{Seat: 1, AI: lsAI("", "")})
	if l2.Seats[1] != engine.Occupant(lsAI("", "")) || !lsHas(events, engine.AIChanged{Seat: 1, AI: lsAI("", "")}) {
		t.Errorf("empty labels not stored: %v, %v", l2.Seats[1], events)
	}
	for _, changed := range []engine.AI{lsAI(odd.Personality, "x"), lsAI("x", odd.Difficulty)} {
		if _, ev := lsDo(t, l, 1, engine.ChangeAI{Seat: 1, AI: changed}); len(ev) == 0 {
			t.Errorf("changing to %v reported nothing", changed)
		}
	}
}

// Setting your own ready flag changes only that flag, and setting it to its
// current value changes nothing: it is not a table change.
func TestPregameSpecSetReadyKeepsOtherFlags(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3)
	for _, p := range []engine.PlayerID{1, 2, 3} {
		l, _ = lsDo(t, l, p, engine.SetReady{Ready: true})
	}
	if l.Ready != [engine.Seats]bool{true, true, true, false} {
		t.Fatalf("Ready = %v", l.Ready)
	}
	l, events := lsDo(t, l, 2, engine.SetReady{Ready: false})
	if l.Ready != [engine.Seats]bool{true, false, true, false} {
		t.Errorf("Ready = %v after player 2 withdrew", l.Ready)
	}
	if !lsHas(events, engine.ReadyChanged{Seat: 1, Ready: false}) {
		t.Errorf("events %v lack ReadyChanged", events)
	}
	again, _ := lsDo(t, l, 2, engine.SetReady{Ready: false})
	if !reflect.DeepEqual(again, l) {
		t.Errorf("setting the same flag changed the game: %v", again)
	}
}

// Every change to the table clears the other flags; the player who made the
// change keeps their own.
func TestPregameSpecTableChangeClearsOtherReadyFlags(t *testing.T) {
	t.Parallel()
	allReady := func(l engine.Pregame) engine.Pregame {
		for _, o := range l.Seats {
			if h, ok := o.(engine.Human); ok {
				l, _ = lsDo(t, l, h.Player, engine.SetReady{Ready: true})
			}
		}
		return l
	}
	// Three humans in seats 0 to 2, seat 3 free.
	withFree := func() engine.Pregame { return allReady(lsJoin(t, lsNew(t, 1), 2, 3)) }
	// The same with an AI in seat 3.
	withAI := func() engine.Pregame {
		l, _ := lsDo(t, lsJoin(t, lsNew(t, 1), 2, 3), 1, engine.AddAI{AI: lsAI("a", "b")})
		return allReady(l)
	}
	tests := []struct {
		name    string
		pregame engine.Pregame
		player  engine.PlayerID
		action  engine.TableAction
		want    [engine.Seats]bool
	}{
		{"join", withFree(), 4, engine.Join{}, [engine.Seats]bool{}},
		{"leave", withFree(), 3, engine.Leave{}, [engine.Seats]bool{}},
		{"host adds an AI", withFree(), 1, engine.AddAI{}, [engine.Seats]bool{true}},
		{"host removes a player", withFree(), 1, engine.RemovePlayer{Player: 3}, [engine.Seats]bool{true}},
		{"host removes an AI", withAI(), 1, engine.RemoveAI{Seat: 3}, [engine.Seats]bool{true}},
		{"host changes an AI", withAI(), 1, engine.ChangeAI{Seat: 3, AI: lsAI("a", "c")}, [engine.Seats]bool{true}},
		{"take an AI's seat", withAI(), 4, engine.TakeAISeat{}, [engine.Seats]bool{}},
		{"host changes an AI to its own labels", withAI(), 1, engine.ChangeAI{Seat: 3, AI: lsAI("a", "b")}, [engine.Seats]bool{true, true, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			after, _ := lsDo(t, tt.pregame, tt.player, tt.action)
			if after.Ready != tt.want {
				t.Errorf("Ready = %v, want %v", after.Ready, tt.want)
			}
		})
	}
}

// Changing an AI to the labels it already has leaves the table exactly as it
// was.
func TestPregameSpecChangeAIToSameLabelsIsNoChange(t *testing.T) {
	t.Parallel()
	l, _ := lsDo(t, lsNew(t, 1), 1, engine.AddAI{AI: lsAI("a", "b")})
	l = lsJoin(t, l, 2)
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	after, _ := lsDo(t, l, 1, engine.ChangeAI{Seat: 1, AI: lsAI("a", "b")})
	if !reflect.DeepEqual(after, l) {
		t.Errorf("game changed: %v, was %v", after, l)
	}
}

// A host adding an AI to the fourth seat does not start the
// game, and the others must be ready again for the new line-up.
func TestPregameSpecAddingFourthSeatDoesNotStart(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, _ = lsDo(t, l, 1, engine.AddAI{}) // seat 2
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	next, _, err := engine.ApplyTable(l, 1, engine.AddAI{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Phase() != engine.PhasePregame {
		t.Fatalf("phase after adding the fourth seat = %v, want the pregame", next.Phase())
	}
	l = next.(engine.Pregame)
	if l.Ready != [engine.Seats]bool{true} {
		t.Errorf("Ready = %v, want only the host", l.Ready)
	}
}

// A game cannot begin with a line-up a ready player has not
// seen. The block names that player.
func TestPregameSpecCannotStartOnLineUpNotSeen(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, _ = lsDo(t, l, 1, engine.AddAI{})
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	l, _ = lsDo(t, l, 1, engine.AddAI{}) // fills seat 3; clears player 2
	err := lsRefused(t, l, 1, engine.StartGame{})
	cs, ok := errors.AsType[engine.CannotStartError](err)
	if !ok {
		t.Fatalf("StartGame gave %T, want CannotStartError", err)
	}
	if want := (engine.StartBlock{NotReady: [engine.Seats]bool{false, true}}); cs.Block != want {
		t.Errorf("Block = %+v, want %+v", cs.Block, want)
	}
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	next, events, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil || next.Phase() != engine.PhaseBidding || !lsHas(events, engine.GameStarted{}) {
		t.Errorf("StartGame = %v, %v, %v; want a started game", next, events, err)
	}
}

// Start needs four occupied seats, and the host marks ready like any human:
// pressing Start does not stand in for it.
func TestPregameSpecStartNeedsFullTableAndHostReady(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	err := lsRefused(t, l, 1, engine.StartGame{})
	cs, ok := errors.AsType[engine.CannotStartError](err)
	if !ok {
		t.Fatalf("StartGame gave %T", err)
	}
	want := engine.StartBlock{Free: [engine.Seats]bool{false, true, true, true}, NotReady: [engine.Seats]bool{true}}
	if cs.Block != want {
		t.Errorf("Block = %+v, want %+v", cs.Block, want)
	}
	for range 3 {
		l, _ = lsDo(t, l, 1, engine.AddAI{})
	}
	err = lsRefused(t, l, 1, engine.StartGame{})
	cs, ok = errors.AsType[engine.CannotStartError](err)
	if !ok || cs.Block != (engine.StartBlock{NotReady: [engine.Seats]bool{true}}) {
		t.Errorf("full table, host not ready: %v", err)
	}
}

// AI players count as ready, and the seating and host chosen in the pregame go
// into the game.
func TestPregameSpecStartWithAIsOnlyHostReady(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("a", "b")})
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("c", "d")})
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("e", "f")})
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	next, _, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatal(err)
	}
	b, ok := next.(engine.Bidding)
	if !ok {
		t.Fatalf("state is %T, want Bidding", next)
	}
	if b.Seats != l.Seats || b.Host != 1 || b.Seed != l.Seed {
		t.Errorf("game has seats %v host %d seed %v", b.Seats, b.Host, b.Seed)
	}
	if b.Number != 1 {
		t.Errorf("round %d, want 1", b.Number)
	}
}

// Table actions are refused once the game has started.
func TestPregameSpecTableActionsRefusedAfterStart(t *testing.T) {
	t.Parallel()
	l := lsNew(t, 1)
	for range 3 {
		l, _ = lsDo(t, l, 1, engine.AddAI{})
	}
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	started, _, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatal(err)
	}
	actions := []engine.TableAction{
		// Not Leave: a started game may be left, which has its own tests.
		engine.Join{}, engine.TakeAISeat{}, engine.SetReady{Ready: true},
		engine.AddAI{}, engine.RemoveAI{Seat: 1}, engine.ChangeAI{Seat: 1},
		engine.RemovePlayer{Player: 1}, engine.StartGame{},
	}
	for _, p := range []engine.PlayerID{1, 2} {
		for _, a := range actions {
			err := lsRefused(t, started, p, a)
			if e, ok := errors.AsType[engine.NotInPregameError](err); !ok || e.Phase != engine.PhaseBidding {
				t.Errorf("player %d, %#v gave %v", p, a, err)
			}
		}
	}
}

// When the host leaves, the role passes to the human seated longest,
// which is not the human in the lowest seat nor the last to leave.
func TestPregameSpecHostPassesToHumanSeatedLongest(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3) // seats 0, 1, 2
	l, _ = lsDo(t, l, 2, engine.Leave{})
	l = lsJoin(t, l, 2) // player 2 returns to seat 1, now the newest
	if seat, _ := engine.SeatOf(l, 2); seat != 1 {
		t.Fatalf("player 2 in seat %d, want 1", seat)
	}
	l, events := lsDo(t, l, 1, engine.Leave{})
	if l.Host != 3 || !lsHas(events, engine.HostChanged{Host: 3}) {
		t.Errorf("Host = %d, events %v; want player 3", l.Host, events)
	}
	l, _ = lsDo(t, l, 3, engine.Leave{})
	if l.Host != 2 {
		t.Errorf("Host = %d, want player 2", l.Host)
	}
}

// Earlier joiners who have left do not count: the longest-seated of those
// still present becomes host.
func TestPregameSpecHostTransferAfterEarlierJoinersLeft(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3, 4) // seats 0 to 3
	l, _ = lsDo(t, l, 2, engine.Leave{})
	l, _ = lsDo(t, l, 3, engine.Leave{})
	l = lsJoin(t, l, 5, 6) // seats 1, 2: newer than player 4
	l, _ = lsDo(t, l, 1, engine.Leave{})
	if l.Host != 4 {
		t.Errorf("Host = %d, want player 4", l.Host)
	}
	if seat, ok := engine.SeatOf(l, l.Host); !ok || seat != 3 {
		t.Errorf("host seat = %d, %v", seat, ok)
	}
}

// A host who leaves passes the role over AIs; a former host who returns does
// not get it back; AIs are never host.
func TestPregameSpecFormerHostDoesNotGetRoleBack(t *testing.T) {
	t.Parallel()
	l, _ := lsDo(t, lsNew(t, 1), 1, engine.AddAI{})
	l = lsJoin(t, l, 2)
	l, _ = lsDo(t, l, 1, engine.Leave{})
	if l.Host != 2 {
		t.Fatalf("Host = %d, want 2", l.Host)
	}
	l = lsJoin(t, l, 1)
	if l.Host != 2 {
		t.Errorf("Host = %d after the former host returned, want 2", l.Host)
	}
	if err := lsRefused(t, l, 1, engine.AddAI{}); !errors.As(err, new(engine.NotHostError)) {
		t.Errorf("former host's AddAI gave %T", err)
	}
}

// Removing another player or leaving as a non-host leaves the host as it was.
func TestPregameSpecHostStaysWhenOthersGo(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2, 3)
	l, events := lsDo(t, l, 1, engine.RemovePlayer{Player: 2})
	if l.Host != 1 {
		t.Errorf("Host = %d, want 1", l.Host)
	}
	for _, e := range events {
		if _, ok := e.(engine.HostChanged); ok {
			t.Errorf("events %v report a host change", events)
		}
	}
}

// A removed player may join again if a seat is available.
func TestPregameSpecRemovedPlayerMayJoinAgain(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, events := lsDo(t, l, 1, engine.RemovePlayer{Player: 2})
	if _, ok := engine.SeatOf(l, 2); ok {
		t.Fatal("removed player still has a seat")
	}
	if !lsHas(events, engine.PlayerLeft{Player: 2, Seat: 1, Removed: true}) {
		t.Errorf("events %v lack PlayerLeft with Removed", events)
	}
	l = lsJoin(t, l, 2)
	if seat, ok := engine.SeatOf(l, 2); !ok || seat != 1 {
		t.Errorf("player 2 rejoined in seat %d, %v", seat, ok)
	}
}

// An unstarted game whose last human has left is empty and has no host, even if
// AIs remain.
func TestPregameSpecEmptyPregameHasNoHost(t *testing.T) {
	t.Parallel()
	l, _ := lsDo(t, lsNew(t, 1), 1, engine.AddAI{})
	l = lsJoin(t, l, 2)
	l, _ = lsDo(t, l, 1, engine.Leave{})
	if l.Empty() {
		t.Fatal("empty with a human seated")
	}
	l, events := lsDo(t, l, 2, engine.Leave{})
	if !l.Empty() || l.Host != 0 {
		t.Errorf("Empty = %v, Host = %d", l.Empty(), l.Host)
	}
	if !lsHas(events, engine.HostChanged{Host: 0}) {
		t.Errorf("events %v lack HostChanged to nobody", events)
	}
	if l.Seats[1] == nil {
		t.Error("the AI was removed along with the last human")
	}
}

// The pregame view is public: every viewer sees the same table, ready flags,
// host and start block; only ViewerIsHost and Join differ.
func TestPregameSpecViewIsPublic(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("a", "b")})
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	wantStart := engine.StartBlock{
		Free:     [engine.Seats]bool{false, false, false, true},
		NotReady: [engine.Seats]bool{true},
	}
	viewers := []engine.Viewer{engine.SeatViewer(0), engine.SeatViewer(1), engine.Spectator()}
	for _, viewer := range viewers {
		v := lsView(t, l, viewer)
		if v.Seats != l.Seats || v.Ready != [engine.Seats]bool{false, true} || v.Host != 1 || v.Start != wantStart {
			t.Errorf("view for %v = %+v", viewer, v)
		}
		if !v.Start.Blocked() {
			t.Error("start not blocked")
		}
		if v.Viewer != viewer {
			t.Errorf("view names viewer %v, want %v", v.Viewer, viewer)
		}
	}
	if !lsView(t, l, engine.SeatViewer(0)).ViewerIsHost {
		t.Error("host's view does not say so")
	}
	if lsView(t, l, engine.SeatViewer(1)).ViewerIsHost || lsView(t, l, engine.Spectator()).ViewerIsHost {
		t.Error("a non-host is told they are the host")
	}
}

// The view says how a viewer with no seat may join: a free seat, an AI's seat
// or full; a seated viewer is offered nothing.
func TestPregameSpecViewJoinOptions(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	if got := lsView(t, l, engine.Spectator()).Join; got != engine.JoinFreeSeat {
		t.Errorf("free seat: Join = %v", got)
	}
	if got := lsView(t, l, engine.SeatViewer(1)).Join; got != engine.JoinNotOffered {
		t.Errorf("seated viewer: Join = %v", got)
	}
	l, _ = lsDo(t, l, 1, engine.AddAI{})
	l, _ = lsDo(t, l, 1, engine.AddAI{})
	if got := lsView(t, l, engine.Spectator()).Join; got != engine.JoinAISeat {
		t.Errorf("AI seat: Join = %v", got)
	}
	l, _ = lsDo(t, l, 3, engine.TakeAISeat{})
	l, _ = lsDo(t, l, 4, engine.TakeAISeat{})
	if got := lsView(t, l, engine.Spectator()).Join; got != engine.JoinFull {
		t.Errorf("four humans: Join = %v", got)
	}
}

// lsGameView returns the shared part of any view of a started game.
func lsGameView(v engine.View) (engine.GameView, bool) {
	switch v := v.(type) {
	case engine.BiddingView:
		return v.GameView, true
	case engine.TrumpSelectionView:
		return v.GameView, true
	case engine.PlayingView:
		return v.GameView, true
	case engine.FinishedView:
		return v.GameView, true
	case engine.PregameView, engine.AbandonedView:
		return engine.GameView{}, false
	}
	return engine.GameView{}, false
}

// The seating and host chosen in the pregame are public in every view of every
// later state, for every viewer.
func TestPregameSpecSeatingAndHostPublicInEveryView(t *testing.T) {
	t.Parallel()
	l := lsJoin(t, lsNew(t, 1), 2)
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("a", "b")})
	l, _ = lsDo(t, l, 1, engine.AddAI{AI: lsAI("c", "d")})
	l, _ = lsDo(t, l, 1, engine.SetReady{Ready: true})
	l, _ = lsDo(t, l, 2, engine.SetReady{Ready: true})
	var state engine.State
	state, _, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatal(err)
	}
	viewers := []engine.Viewer{engine.Spectator(), engine.SeatViewer(0), engine.SeatViewer(1), engine.SeatViewer(3)}
	for steps := 0; ; steps++ {
		for _, viewer := range viewers {
			gv, ok := lsGameView(engine.ViewFor(state, viewer))
			if !ok || gv.Seats != l.Seats || gv.Host != 1 {
				t.Fatalf("step %d, %v: seats %v host %d", steps, viewer, gv.Seats, gv.Host)
			}
		}
		seat, ok := engine.ToAct(state)
		if !ok {
			break
		}
		legal := engine.LegalActions(state)
		if len(legal) == 0 {
			t.Fatalf("step %d: nobody can act", steps)
		}
		state, _, err = engine.Apply(state, seat, legal[0])
		if err != nil {
			t.Fatalf("step %d: %v", steps, err)
		}
	}
	if state.Phase() != engine.PhaseFinished {
		t.Errorf("game ended in phase %v", state.Phase())
	}
}

// --- properties ---

// lsModel tracks what the rules say about ready flags, by player.
type lsModel struct{ ready map[engine.PlayerID]bool }

func (m lsModel) clone() lsModel {
	c := lsModel{ready: map[engine.PlayerID]bool{}}
	for p, r := range m.ready {
		c.ready[p] = r
	}
	return c
}

func lsStrip(l engine.Pregame) engine.Pregame {
	for i, o := range l.Seats {
		if h, ok := o.(engine.Human); ok {
			h.Joined = 0
			l.Seats[i] = h
		}
	}
	return l
}

func lsLowest(l engine.Pregame, match func(engine.Occupant) bool) (engine.Seat, bool) {
	for i, o := range l.Seats {
		if match(o) {
			return engine.Seat(i), true
		}
	}
	return 0, false
}

func lsIsFree(o engine.Occupant) bool { return o == nil }

func lsIsAI(o engine.Occupant) bool {
	_, ok := o.(engine.AI)
	return ok
}

func lsHoldsAI(l engine.Pregame, seat engine.Seat) bool {
	return int(seat) < engine.Seats && lsIsAI(l.Seats[seat])
}

func lsBlock(l engine.Pregame, m lsModel) engine.StartBlock {
	var b engine.StartBlock
	for i, o := range l.Seats {
		switch o := o.(type) {
		case nil:
			b.Free[i] = true
		case engine.Human:
			b.NotReady[i] = !m.ready[o.Player]
		case engine.AI:
		}
	}
	return b
}

// lsAccepts says from the rules whether the action is allowed.
func lsAccepts(l engine.Pregame, m lsModel, player engine.PlayerID, action engine.TableAction) bool {
	_, seated := lsSeatOf(l, player)
	_, hasFree := lsLowest(l, lsIsFree)
	_, hasAI := lsLowest(l, lsIsAI)
	host := seated && player == l.Host
	switch a := action.(type) {
	case engine.Join:
		return !seated && hasFree
	case engine.TakeAISeat:
		return !seated && !hasFree && hasAI
	case engine.Leave:
		return seated
	case engine.SetReady:
		return seated
	case engine.AddAI:
		return host && hasFree
	case engine.RemoveAI:
		return host && lsHoldsAI(l, a.Seat)
	case engine.ChangeAI:
		return host && lsHoldsAI(l, a.Seat)
	case engine.RemovePlayer:
		_, targetSeated := lsSeatOf(l, a.Player)
		return host && a.Player != player && targetSeated
	case engine.StartGame:
		return host && !lsBlock(l, m).Blocked()
	case engine.TakeSeatBack:
		// Leaving an unstarted game frees the seat, so there is never one to
		// take back.
	}
	return false
}

// lsExpect builds the game the rules require after an accepted action,
// with join numbers zeroed, and the ready model that goes with it.
func lsExpect(before engine.Pregame, m lsModel, player engine.PlayerID, action engine.TableAction) (engine.Pregame, lsModel) {
	after := lsStrip(before)
	nm := m.clone()
	joined := map[engine.PlayerID]int{}
	for _, o := range before.Seats {
		if h, ok := o.(engine.Human); ok {
			joined[h.Player] = h.Joined
		}
	}
	changed := false
	var left engine.PlayerID
	switch a := action.(type) {
	case engine.Join:
		free, _ := lsLowest(before, lsIsFree)
		after.Seats[free] = engine.Human{Player: player}
		nm.ready[player] = false
		changed = true
	case engine.TakeAISeat:
		target, _ := lsLowest(before, lsIsAI)
		after.Seats[target] = engine.Human{Player: player}
		nm.ready[player] = false
		changed = true
	case engine.Leave:
		seat, _ := lsSeatOf(before, player)
		after.Seats[seat] = nil
		left = player
		changed = true
	case engine.SetReady:
		nm.ready[player] = a.Ready
	case engine.AddAI:
		free, _ := lsLowest(before, lsIsFree)
		after.Seats[free] = a.AI
		changed = true
	case engine.RemoveAI:
		after.Seats[a.Seat] = nil
		changed = true
	case engine.ChangeAI:
		if before.Seats[a.Seat] != engine.Occupant(a.AI) {
			after.Seats[a.Seat] = a.AI
			changed = true
		}
	case engine.RemovePlayer:
		seat, _ := lsSeatOf(before, a.Player)
		after.Seats[seat] = nil
		left = a.Player
		changed = true
	case engine.StartGame, engine.TakeSeatBack:
	}
	if left != 0 {
		delete(nm.ready, left)
		if left == before.Host {
			after.Host = 0
			best := 0
			for _, o := range after.Seats {
				if h, ok := o.(engine.Human); ok {
					if j := joined[h.Player]; after.Host == 0 || j < best {
						after.Host, best = h.Player, j
					}
				}
			}
		}
	}
	if changed {
		for p := range nm.ready {
			if p != player {
				nm.ready[p] = false
			}
		}
	}
	after.Ready = [engine.Seats]bool{}
	for i, o := range after.Seats {
		if h, ok := o.(engine.Human); ok {
			after.Ready[i] = nm.ready[h.Player]
		}
	}
	return after, nm
}

// lsCheckInvariants checks what must hold of every game in its pregame.
func lsCheckInvariants(t lsT, l engine.Pregame, m lsModel) {
	t.Helper()
	seen := map[engine.PlayerID]engine.Seat{}
	joined := map[int]bool{}
	humans := 0
	for i, o := range l.Seats {
		switch o := o.(type) {
		case nil:
			if l.Ready[i] {
				t.Fatalf("free seat %d is marked ready", i)
			}
		case engine.AI:
			if l.Ready[i] {
				t.Fatalf("AI seat %d is marked ready", i)
			}
		case engine.Human:
			humans++
			if o.Player <= 0 {
				t.Fatalf("seat %d holds player %d", i, o.Player)
			}
			if prev, dup := seen[o.Player]; dup {
				t.Fatalf("player %d in seats %d and %d", o.Player, prev, i)
			}
			seen[o.Player] = engine.Seat(i)
			if joined[o.Joined] {
				t.Fatalf("two humans share join number %d", o.Joined)
			}
			joined[o.Joined] = true
			if l.Ready[i] != m.ready[o.Player] {
				t.Fatalf("seat %d ready = %v, want %v", i, l.Ready[i], m.ready[o.Player])
			}
			if got, ok := engine.SeatOf(l, o.Player); !ok || got != engine.Seat(i) {
				t.Fatalf("SeatOf(%d) = %d, %v; want %d", o.Player, got, ok, i)
			}
		}
	}
	if l.Empty() != (humans == 0) {
		t.Fatalf("Empty = %v with %d humans", l.Empty(), humans)
	}
	if (l.Host != 0) != (humans > 0) {
		t.Fatalf("host %d with %d humans", l.Host, humans)
	}
	if humans > 0 {
		if _, ok := seen[l.Host]; !ok {
			t.Fatalf("host %d is not seated", l.Host)
		}
	}
}

// lsCheckViews checks every viewer's view against the table and against what
// ApplyTable then accepts.
func lsCheckViews(t lsT, l engine.Pregame, m lsModel, players []engine.PlayerID) {
	t.Helper()
	wantStart := lsBlock(l, m)
	_, hasFree := lsLowest(l, lsIsFree)
	_, hasAI := lsLowest(l, lsIsAI)
	for _, p := range append([]engine.PlayerID{0}, players...) {
		viewer := engine.Spectator()
		seat, seated := lsSeatOf(l, p)
		if seated {
			viewer = engine.SeatViewer(seat)
		}
		v := lsView(t, l, viewer)
		if v.Seats != l.Seats || v.Ready != l.Ready || v.Host != l.Host {
			t.Fatalf("view for player %d differs from the table: %+v", p, v)
		}
		if v.Start != wantStart {
			t.Fatalf("view for player %d: Start = %+v, want %+v", p, v.Start, wantStart)
		}
		if v.ViewerIsHost != (seated && p == l.Host) {
			t.Fatalf("view for player %d: ViewerIsHost = %v", p, v.ViewerIsHost)
		}
		wantJoin := engine.JoinFull
		switch {
		case seated:
			wantJoin = engine.JoinNotOffered
		case hasFree:
			wantJoin = engine.JoinFreeSeat
		case hasAI:
			wantJoin = engine.JoinAISeat
		}
		if v.Join != wantJoin {
			t.Fatalf("view for player %d: Join = %v, want %v", p, v.Join, wantJoin)
		}
		if p == 0 {
			continue
		}
		_, _, joinErr := engine.ApplyTable(l, p, engine.Join{})
		if (joinErr == nil) != (v.Join == engine.JoinFreeSeat) {
			t.Fatalf("player %d: view offers %v but Join gave %v", p, v.Join, joinErr)
		}
		_, _, takeErr := engine.ApplyTable(l, p, engine.TakeAISeat{})
		if (takeErr == nil) != (v.Join == engine.JoinAISeat) {
			t.Fatalf("player %d: view offers %v but TakeAISeat gave %v", p, v.Join, takeErr)
		}
		_, _, startErr := engine.ApplyTable(l, p, engine.StartGame{})
		if (startErr == nil) != (v.ViewerIsHost && !v.Start.Blocked()) {
			t.Fatalf("player %d: view (host %v, blocked %v) but StartGame gave %v", p, v.ViewerIsHost, v.Start.Blocked(), startErr)
		}
		if cs, ok := errors.AsType[engine.CannotStartError](startErr); ok && cs.Block != v.Start {
			t.Fatalf("player %d: CannotStartError block %+v, view %+v", p, cs.Block, v.Start)
		}
	}
}

func lsDrawAction(t *rapid.T) engine.TableAction {
	ai := engine.AI{
		Personality: rapid.SampledFrom([]string{"p", "q"}).Draw(t, "personality"),
		Difficulty:  rapid.SampledFrom([]string{"x", "y"}).Draw(t, "difficulty"),
	}
	seat := engine.Seat(rapid.IntRange(0, 5).Draw(t, "seat"))
	switch k := rapid.IntRange(0, 16).Draw(t, "kind"); {
	case k < 3:
		return engine.Join{}
	case k == 3:
		return engine.TakeAISeat{}
	case k == 4:
		return engine.Leave{}
	case k < 8:
		return engine.SetReady{Ready: true}
	case k == 8:
		return engine.SetReady{Ready: false}
	case k < 11:
		return engine.AddAI{AI: ai}
	case k == 11:
		return engine.RemoveAI{Seat: seat}
	case k < 14:
		return engine.ChangeAI{Seat: seat, AI: ai}
	case k == 14:
		return engine.RemovePlayer{Player: engine.PlayerID(rapid.IntRange(1, 6).Draw(t, "target"))}
	case k == 15:
		return engine.TakeSeatBack{}
	default:
		return engine.StartGame{}
	}
}

// lsCheckStarted checks a state that StartGame produced from before.
func lsCheckStarted(t lsT, before engine.Pregame, m lsModel, next engine.State, events []engine.Event) {
	t.Helper()
	b, ok := next.(engine.Bidding)
	if !ok {
		t.Fatalf("StartGame gave %T, want Bidding", next)
	}
	if !lsHas(events, engine.GameStarted{}) {
		t.Fatalf("events %v lack GameStarted", events)
	}
	if b.Seats != before.Seats || b.Host != before.Host || b.Seed != before.Seed {
		t.Fatalf("started game has seats %v host %d", b.Seats, b.Host)
	}
	for i, o := range b.Seats {
		switch o := o.(type) {
		case nil:
			t.Fatalf("started with seat %d free", i)
		case engine.Human:
			if !m.ready[o.Player] {
				t.Fatalf("started with player %d not ready", o.Player)
			}
		case engine.AI:
		}
	}
}

// Over random sequences of table actions by five players (some never seated)
// the game keeps its invariants, refuses and accepts exactly as the rules
// say, and its views agree with what ApplyTable then does.
func TestPregameSpecPropertyRandomTableActions(t *testing.T) {
	t.Parallel()
	players := []engine.PlayerID{1, 2, 3, 4, 5}
	rapid.Check(t, func(rt *rapid.T) {
		l := lsNew(rt, 1)
		m := lsModel{ready: map[engine.PlayerID]bool{1: false}}
		steps := rapid.IntRange(1, 60).Draw(rt, "steps")
		for range steps {
			lsCheckInvariants(rt, l, m)
			lsCheckViews(rt, l, m, players)
			player := rapid.SampledFrom(players).Draw(rt, "player")
			action := lsDrawAction(rt)

			next, events, err := engine.ApplyTable(l, player, action)
			if !lsAccepts(l, m, player, action) {
				if err == nil {
					rt.Fatalf("player %d, %#v accepted but should be refused", player, action)
				}
				if _, ok := errors.AsType[engine.RuleError](err); !ok {
					rt.Fatalf("player %d, %#v: %T is not a RuleError", player, action, err)
				}
				if next != nil || events != nil {
					rt.Fatalf("refused action returned %v, %v", next, events)
				}
				continue
			}
			if err != nil {
				rt.Fatalf("player %d, %#v refused: %v", player, action, err)
			}
			if _, start := action.(engine.StartGame); start {
				lsCheckStarted(rt, l, m, next, events)
				// A started game refuses every table action of the pregame.
				// Leaving and returning belong to a started game, and have
				// their own tests.
				after := lsDrawAction(rt)
				_, leave := after.(engine.Leave)
				_, back := after.(engine.TakeSeatBack)
				if leave || back {
					return
				}
				_, _, err := engine.ApplyTable(next, player, after)
				if _, ok := errors.AsType[engine.NotInPregameError](err); !ok {
					rt.Fatalf("table action in a started game gave %v", err)
				}
				return
			}
			after, ok := next.(engine.Pregame)
			if !ok {
				rt.Fatalf("state is %T, want a Pregame", next)
			}
			want, nm := lsExpect(l, m, player, action)
			if got := lsStrip(after); !reflect.DeepEqual(got, want) {
				rt.Fatalf("player %d, %#v:\n got %+v\nwant %+v", player, action, got, want)
			}
			lsCheckJoined(rt, l, after)
			l, m = after, nm
			if l.Empty() {
				lsCheckInvariants(rt, l, m)
				return
			}
		}
		lsCheckInvariants(rt, l, m)
		lsCheckViews(rt, l, m, players)

		// Finale: fill the table with AIs and make every human ready; the
		// host must then be able to start, and the game carries the table.
		host := l.Host
		for {
			next, _, err := engine.ApplyTable(l, host, engine.AddAI{})
			if err != nil {
				break
			}
			l = next.(engine.Pregame)
		}
		m = lsModel{ready: map[engine.PlayerID]bool{}}
		for _, o := range l.Seats {
			if h, ok := o.(engine.Human); ok {
				l, _ = lsDo(rt, l, h.Player, engine.SetReady{Ready: true})
				m.ready[h.Player] = true
			}
		}
		next, events, err := engine.ApplyTable(l, host, engine.StartGame{})
		if err != nil {
			rt.Fatalf("full ready table could not start: %v", err)
		}
		lsCheckStarted(rt, l, m, next, events)
	})
}

// lsCheckJoined checks join numbers: unchanged for those who stayed seated,
// and higher than everyone else's for a player who has just sat down.
func lsCheckJoined(t lsT, before, after engine.Pregame) {
	t.Helper()
	old := map[engine.PlayerID]int{}
	maxOld := 0
	for _, o := range before.Seats {
		if h, ok := o.(engine.Human); ok {
			old[h.Player] = h.Joined
			maxOld = max(maxOld, h.Joined)
		}
	}
	for _, o := range after.Seats {
		h, ok := o.(engine.Human)
		if !ok {
			continue
		}
		if prev, was := old[h.Player]; was {
			if h.Joined != prev {
				t.Fatalf("player %d's join number went from %d to %d", h.Player, prev, h.Joined)
			}
		} else if h.Joined <= maxOld {
			t.Fatalf("new player %d has join number %d, not above %d", h.Player, h.Joined, maxOld)
		}
	}
}
