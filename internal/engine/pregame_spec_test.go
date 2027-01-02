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

// One case of each reason a change to an unstarted table is
// refused. Which changes are refused is the property's to check.
func TestPregameSpecEachRefusalHasItsOwnError(t *testing.T) {
	t.Parallel()
	// The host in seat 0, player 2 in seat 1 and two free seats; then the same
	// filled by two humans, and by two AI players.
	open := lsJoin(t, lsNew(t, 1), 2)
	humans := lsJoin(t, open, 3, 4)
	withAIs, _ := lsDo(t, open, 1, engine.AddAI{})
	withAIs, _ = lsDo(t, withAIs, 1, engine.AddAI{})

	for _, c := range []struct {
		pregame engine.Pregame
		player  engine.PlayerID
		action  engine.TableAction
		want    error
	}{
		{open, 2, engine.Join{}, engine.AlreadySeatedError{Seat: 1}},
		{withAIs, 2, engine.TakeAISeat{}, engine.AlreadySeatedError{Seat: 1}},
		{humans, 5, engine.Join{}, engine.GameFullError{}},
		{humans, 5, engine.TakeAISeat{}, engine.GameFullError{}},
		{humans, 1, engine.AddAI{}, engine.GameFullError{}},
		{open, 5, engine.TakeAISeat{}, engine.FreeSeatAvailableError{}},
		{open, 5, engine.Leave{}, engine.NotSeatedError{Player: 5}},
		{open, 5, engine.SetReady{Ready: true}, engine.NotSeatedError{Player: 5}},
		{open, 1, engine.RemovePlayer{Player: 5}, engine.NotSeatedError{Player: 5}},
		{open, 1, engine.TakeSeatBack{}, engine.NoSeatToTakeBackError{}},
		{withAIs, 2, engine.AddAI{}, engine.NotHostError{}},
		{withAIs, 2, engine.RemoveAI{Seat: 2}, engine.NotHostError{}},
		{withAIs, 2, engine.ChangeAI{Seat: 2}, engine.NotHostError{}},
		{withAIs, 2, engine.RemovePlayer{Player: 1}, engine.NotHostError{}},
		{withAIs, 2, engine.StartGame{}, engine.NotHostError{}},
		{open, 1, engine.RemovePlayer{Player: 1}, engine.CannotRemoveSelfError{}},
		{open, 1, engine.RemoveAI{Seat: 1}, engine.SeatNotAIError{Seat: 1}},
		{open, 1, engine.ChangeAI{Seat: 200}, engine.SeatNotAIError{Seat: 200}},
		{open, 1, engine.StartGame{}, engine.CannotStartError{Block: engine.StartBlock{
			Free:     [engine.Seats]bool{false, false, true, true},
			NotReady: [engine.Seats]bool{true, true},
		}}},
	} {
		if err := lsRefused(t, c.pregame, c.player, c.action); err != c.want {
			t.Errorf("player %d, %#v: error %#v, want %#v", c.player, c.action, err, c.want)
		}
	}
}

// What each change to a table of ready players reports, and whose ready flag
// it leaves: only that of the player who made it, and everyone's when nothing
// changed. The property below makes the host's changes too seldom to rely on.
func TestPregameSpecEachChangeToAReadyTable(t *testing.T) {
	t.Parallel()
	ada := lsAI("a", "b")
	ada.Name = "Ada"
	renamed, changed := ada, lsAI("c", "b")
	renamed.Name, changed.Name = "HAL", "HAL"
	ready := func(l engine.Pregame) engine.Pregame {
		for p := engine.PlayerID(1); p <= 3; p++ {
			l, _ = lsDo(t, l, p, engine.SetReady{Ready: true})
		}
		return l
	}
	three := lsJoin(t, lsNew(t, 1), 2, 3)
	withAda, _ := lsDo(t, three, 1, engine.AddAI{AI: ada})
	withFree, withAI := ready(three), ready(withAda)
	stillAda := changed
	stillAda.Name = "Ada"

	for _, c := range []struct {
		name    string
		pregame engine.Pregame
		player  engine.PlayerID
		action  engine.TableAction
		events  []engine.Event
		ready   [engine.Seats]bool
		seat3   engine.Occupant
	}{
		{"join", withFree, 4, engine.Join{}, []engine.Event{engine.PlayerJoined{}}, [engine.Seats]bool{}, engine.Human{Player: 4, Joined: 4}},
		{"take an AI's seat", withAI, 4, engine.TakeAISeat{}, []engine.Event{engine.PlayerJoined{}}, [engine.Seats]bool{}, engine.Human{Player: 4, Joined: 4}},
		{"leave", withAI, 2, engine.Leave{}, []engine.Event{engine.PlayerLeft{}}, [engine.Seats]bool{}, ada},
		{"the host leaves", withAI, 1, engine.Leave{}, []engine.Event{engine.PlayerLeft{}, engine.HostChanged{}}, [engine.Seats]bool{}, ada},
		{"no longer ready", withAI, 2, engine.SetReady{}, []engine.Event{engine.ReadyChanged{}}, [engine.Seats]bool{true, false, true}, ada},
		{"add an AI", withFree, 1, engine.AddAI{AI: ada}, []engine.Event{engine.AIAdded{}}, [engine.Seats]bool{true}, ada},
		{"remove an AI", withAI, 1, engine.RemoveAI{Seat: 3}, []engine.Event{engine.AIRemoved{}}, [engine.Seats]bool{true}, nil},
		{"change an AI, which keeps its name", withAI, 1, engine.ChangeAI{Seat: 3, AI: changed}, []engine.Event{engine.AIChanged{}}, [engine.Seats]bool{true}, stillAda},
		{"change an AI to its own labels", withAI, 1, engine.ChangeAI{Seat: 3, AI: renamed}, nil, [engine.Seats]bool{true, true, true}, ada},
		{"remove a player", withAI, 1, engine.RemovePlayer{Player: 2}, []engine.Event{engine.PlayerLeft{}}, [engine.Seats]bool{true}, ada},
	} {
		t.Run(c.name, func(t *testing.T) {
			after, events := lsDo(t, c.pregame, c.player, c.action)
			if !slices.Equal(events, c.events) {
				t.Errorf("events %#v, want %#v", events, c.events)
			}
			if after.Ready != c.ready {
				t.Errorf("Ready = %v, want %v", after.Ready, c.ready)
			}
			if after.Seats[3] != c.seat3 {
				t.Errorf("seat 3 = %#v, want %#v", after.Seats[3], c.seat3)
			}
		})
	}
}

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
	case engine.PregameView:
		return engine.GameView{}, false
	}
	return engine.GameView{}, false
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
// with join numbers zeroed, the ready model that goes with it and the events.
func lsExpect(before engine.Pregame, m lsModel, player engine.PlayerID, action engine.TableAction) (engine.Pregame, lsModel, []engine.Event) {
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
	var events []engine.Event
	switch a := action.(type) {
	case engine.Join:
		free, _ := lsLowest(before, lsIsFree)
		after.Seats[free] = engine.Human{Player: player}
		nm.ready[player] = false
		changed = true
		events = append(events, engine.PlayerJoined{})
	case engine.TakeAISeat:
		target, _ := lsLowest(before, lsIsAI)
		after.Seats[target] = engine.Human{Player: player}
		nm.ready[player] = false
		changed = true
		events = append(events, engine.PlayerJoined{})
	case engine.Leave:
		seat, _ := lsSeatOf(before, player)
		after.Seats[seat] = nil
		left = player
		changed = true
	case engine.SetReady:
		if nm.ready[player] != a.Ready {
			events = append(events, engine.ReadyChanged{})
		}
		nm.ready[player] = a.Ready
	case engine.AddAI:
		free, _ := lsLowest(before, lsIsFree)
		after.Seats[free] = a.AI
		changed = true
		events = append(events, engine.AIAdded{})
	case engine.RemoveAI:
		after.Seats[a.Seat] = nil
		changed = true
		events = append(events, engine.AIRemoved{})
	case engine.ChangeAI:
		// The name is the seat's, whatever name the action carries.
		ai := a.AI
		ai.Name = before.Seats[a.Seat].(engine.AI).Name
		if before.Seats[a.Seat] != engine.Occupant(ai) {
			after.Seats[a.Seat] = ai
			changed = true
			events = append(events, engine.AIChanged{})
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
		events = append(events, engine.PlayerLeft{})
		if left == before.Host {
			events = append(events, engine.HostChanged{})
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
	return after, nm, events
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
	if engine.Empty(l) != (humans == 0) {
		t.Fatalf("Empty = %v with %d humans", engine.Empty(l), humans)
	}
	if host, ok := engine.HostOf(l); host != l.Host || ok != (humans > 0) {
		t.Fatalf("HostOf = %d, %v with host %d and %d humans", host, ok, l.Host, humans)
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
		if last := seated && len(m.ready) == 1; v.LeaveDeletesGame != last {
			t.Fatalf("view for player %d: LeaveDeletesGame = %v, want %v", p, v.LeaveDeletesGame, last)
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
		Version:     engine.AIVersion{Major: 1, Minor: rapid.IntRange(0, 1).Draw(t, "version")},
		Name:        rapid.SampledFrom([]string{"Ada", "HAL"}).Draw(t, "name"),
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
// An AI player's seat takes the version the action gives for it, and keeps
// its name and labels.
func lsCheckStarted(t lsT, before engine.Pregame, m lsModel, versions [engine.Seats]engine.AIVersion, next engine.State, events []engine.Event) {
	t.Helper()
	wantSeats := before.Seats
	for i, o := range wantSeats {
		if ai, ok := o.(engine.AI); ok {
			ai.Version = versions[i]
			wantSeats[i] = ai
		}
	}
	b, ok := next.(engine.Bidding)
	if !ok {
		t.Fatalf("StartGame gave %T, want Bidding", next)
	}
	if !lsHas(events, engine.GameStarted{}) {
		t.Fatalf("events %v lack GameStarted", events)
	}
	if b.Seats != wantSeats || b.Host != before.Host || b.Seed != before.Seed {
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
		if l.Seats != [engine.Seats]engine.Occupant{engine.Human{Player: 1, Joined: 1}} || l.Host != 1 {
			rt.Fatalf("a new game is %+v, want its creator as host in seat 0", l)
		}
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
				lsCheckStarted(rt, l, m, [engine.Seats]engine.AIVersion{}, next, events)
				return
			}
			after, ok := next.(engine.Pregame)
			if !ok {
				rt.Fatalf("state is %T, want a Pregame", next)
			}
			want, nm, wantEvents := lsExpect(l, m, player, action)
			if !slices.Equal(events, wantEvents) {
				rt.Fatalf("player %d, %#v: events %#v, want %#v", player, action, events, wantEvents)
			}
			if got := lsStrip(after); !reflect.DeepEqual(got, want) {
				rt.Fatalf("player %d, %#v:\n got %+v\nwant %+v", player, action, got, want)
			}
			lsCheckJoined(rt, l, after)
			l, m = after, nm
			if engine.Empty(l) {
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
		start := engine.StartGame{Versions: [engine.Seats]engine.AIVersion{{Major: 4, Minor: 1}, {Major: 5}, {Major: 6, Minor: 10}, {Major: 7}}}
		next, events, err := engine.ApplyTable(l, host, start)
		if err != nil {
			rt.Fatalf("full ready table could not start: %v", err)
		}
		lsCheckStarted(rt, l, m, start.Versions, next, events)

		// A started game refuses every table action of the pregame, from the
		// host and from a player with no seat.
		for _, action := range []engine.TableAction{
			engine.Join{}, engine.TakeAISeat{}, engine.SetReady{Ready: true}, engine.AddAI{},
			engine.RemoveAI{Seat: 1}, engine.ChangeAI{Seat: 1}, engine.RemovePlayer{Player: 2}, start,
		} {
			for _, player := range []engine.PlayerID{host, 99} {
				if err := lsRefused(rt, next, player, action); err != error(engine.NotInPregameError{Phase: engine.PhaseBidding}) {
					rt.Fatalf("player %d, %#v in a started game gave %v", player, action, err)
				}
			}
		}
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
