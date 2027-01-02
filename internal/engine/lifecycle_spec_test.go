package engine_test

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Tests of leaving and returning in a started game against the rules of the
// table. Every expected value comes from those rules, not from the code.
//
// The games here have four humans, players 1 to 4, who joined in that order,
// so player n sits in seat n-1 and player 1 is the host.

// lcStandIn is the AI the caller supplies when player p leaves. Each player
// gets different labels so that a mix-up between seats shows.
func lcStandIn(p engine.PlayerID) engine.AI {
	n := int(p)
	return engine.AI{
		Personality: "standin", Difficulty: string(rune('a' + n)),
		Version: engine.AIVersion{Major: n}, Name: string(rune('A' + n)),
	}
}

// lcGame returns round 1 of a started game of four humans, from the pregame.
func lcGame(t lsT) engine.State {
	t.Helper()
	l := lsJoin(t, lsNew(t, 1), 2, 3, 4)
	for p := engine.PlayerID(1); p <= 4; p++ {
		l, _ = lsDo(t, l, p, engine.SetReady{Ready: true})
	}
	state, _, err := engine.ApplyTable(l, 1, engine.StartGame{})
	if err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	return state
}

// lcGameOf returns the part every started phase carries.
func lcGameOf(s engine.State) (engine.Game, bool) {
	switch s := s.(type) {
	case engine.Bidding:
		return s.Game, true
	case engine.TrumpSelection:
		return s.Game, true
	case engine.Playing:
		return s.Game, true
	case engine.Finished:
		return s.Game, true
	case engine.Pregame:
		return engine.Game{}, false
	}
	return engine.Game{}, false
}

func lcInProgress(s engine.State) bool {
	switch s.Phase() {
	case engine.PhaseBidding, engine.PhaseTrumpSelection, engine.PhasePlaying:
		return true
	case engine.PhasePregame, engine.PhaseFinished:
	}
	return false
}

// lcSansTable returns the state with the seating and host blanked, so that two
// states compare equal when only who sits where differs.
func lcSansTable(s engine.State) engine.State {
	switch s := s.(type) {
	case engine.Bidding:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.TrumpSelection:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Playing:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Finished:
		s.Seats, s.Host = [engine.Seats]engine.Occupant{}, 0
		return s
	case engine.Pregame:
		return s
	}
	return s
}

// lcHands returns the cards each seat holds in a round in progress.
func lcHands(s engine.State) (engine.Hands, bool) {
	switch s := s.(type) {
	case engine.Bidding:
		return s.Hands, true
	case engine.TrumpSelection:
		return s.Hands, true
	case engine.Playing:
		return s.Hands, true
	case engine.Pregame, engine.Finished:
	}
	return engine.Hands{}, false
}

// lcMove makes the first legal move of the seat to act, by that seat.
func lcMove(t lsT, s engine.State) engine.State {
	t.Helper()
	seat, ok := engine.ToAct(s)
	legal := engine.LegalActions(s)
	if !ok || len(legal) == 0 {
		t.Fatalf("no move due in %T", s)
	}
	next, _, err := engine.Apply(s, seat, legal[0])
	if err != nil {
		t.Fatalf("seat %d, %#v: %v", seat, legal[0], err)
	}
	return next
}

// lcAdvance makes moves until the state satisfies until.
func lcAdvance(t lsT, s engine.State, until func(engine.State) bool) engine.State {
	t.Helper()
	for range 2000 {
		if until(s) {
			return s
		}
		s = lcMove(t, s)
	}
	t.Fatalf("condition not reached")
	return s
}

type lcCase struct {
	name  string
	state engine.State
}

func lcLeave(t lsT, s engine.State, p engine.PlayerID) (engine.State, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(s, p, engine.Leave{StandIn: lcStandIn(p)})
	if err != nil {
		t.Fatalf("player %d leaving: %v", p, err)
	}
	return next, events
}

func lcReturn(t lsT, s engine.State, p engine.PlayerID) (engine.State, []engine.Event) {
	t.Helper()
	next, events, err := engine.ApplyTable(s, p, engine.TakeSeatBack{})
	if err != nil {
		t.Fatalf("player %d returning: %v", p, err)
	}
	return next, events
}

func lcHost(s engine.State) engine.PlayerID {
	g, _ := lcGameOf(s)
	return g.Host
}

func lcHostChanged(events []engine.Event) bool {
	return lsHas(events, engine.HostChanged{})
}

func lcGV(t lsT, v engine.View) engine.GameView {
	t.Helper()
	gv, ok := lsGameView(v)
	if !ok {
		t.Fatalf("view is %T, want one of a started game", v)
	}
	return gv
}

// lcJoinedOrder reports whether the humans, and the originals of the seats
// that stand-ins hold, are ordered by when they sat down as players 1 to 4.
func lcJoinedOrder(s engine.State) bool {
	g, _ := lcGameOf(s)
	last := -1
	for _, o := range g.Seats {
		var j int
		switch o := o.(type) {
		case engine.Human:
			j = o.Joined
		case engine.AI:
			j = o.Original.Joined
		case nil:
			return false
		}
		if j <= last {
			return false
		}
		last = j
	}
	return true
}

// When the host leaves the role passes to the longest-seated
// human still playing; a returning player keeps their original place in that
// order; a returning former host does not get the role back.
func TestLifecycleSpecHostPassesInSeatedLongestOrder(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	if !lcJoinedOrder(state) {
		t.Fatal("the pregame did not number the humans in the order they sat down")
	}
	// Player 2 leaves and returns: if the return counted as sitting down anew,
	// player 3 would now be longer seated.
	state, _ = lcLeave(t, state, 2)
	state, _ = lcReturn(t, state, 2)
	if !lcJoinedOrder(state) {
		t.Error("returning changed the order of who has been seated longest")
	}

	state, events := lcLeave(t, state, 1)
	if !lcHostChanged(events) || lcHost(state) != 2 {
		t.Errorf("host %d, events %v; want the host passed to player 2", lcHost(state), events)
	}
	if !lsHas(events, engine.PlayerLeft{}) {
		t.Errorf("events %v lack PlayerLeft", events)
	}

	state, events = lcReturn(t, state, 1)
	if lcHostChanged(events) || lcHost(state) != 2 {
		t.Errorf("host %d, events %v; the former host got the role back", lcHost(state), events)
	}

	// Player 1 is again the longest seated of those playing, so when player 2
	// leaves, the role passes to player 1.
	state, events = lcLeave(t, state, 2)
	if !lcHostChanged(events) || lcHost(state) != 1 {
		t.Errorf("host %d, events %v; want the role to pass to player 1", lcHost(state), events)
	}
	state, _ = lcReturn(t, state, 2)
	if lcHost(state) != 1 {
		t.Errorf("host %d after a return, want 1", lcHost(state))
	}
}

func lcNilIfEmpty[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return s
}

func lcHandOf(v engine.View) []engine.Card {
	switch v := v.(type) {
	case engine.BiddingView:
		return v.Hand
	case engine.TrumpSelectionView:
		return v.Hand
	case engine.PlayingView:
		return v.Hand
	case engine.PregameView, engine.FinishedView:
	}
	return nil
}

// lcChoices counts the legal bids, trumps or playable cards a view offers.
func lcChoices(v engine.View) int {
	switch v := v.(type) {
	case engine.BiddingView:
		return len(v.Options)
	case engine.TrumpSelectionView:
		return len(v.Choices)
	case engine.PlayingView:
		return len(v.Playable)
	case engine.PregameView, engine.FinishedView:
	}
	return 0
}

// lcAsSpectator blanks what may differ between an away player's view and a
// spectator's, so that the rest can be compared.
func lcAsSpectator(v engine.View) engine.View {
	switch v := v.(type) {
	case engine.BiddingView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Options = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Options)
		return v
	case engine.TrumpSelectionView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Choices = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Choices)
		return v
	case engine.PlayingView:
		v.Viewer, v.CanTakeSeatBack = engine.Spectator(), false
		v.Hand, v.Playable = lcNilIfEmpty(v.Hand), lcNilIfEmpty(v.Playable)
		return v
	case engine.PregameView, engine.FinishedView:
	}
	return v
}

// lcModel is the lifecycle as the rules describe it, for players 1 to 4
// who joined in that order.
type lcModel struct {
	away map[engine.PlayerID]bool
	host engine.PlayerID
	over bool // the last human playing has left
}

// playing lists the humans still playing, longest seated first.
func (m *lcModel) playing() []engine.PlayerID {
	var out []engine.PlayerID
	for p := engine.PlayerID(1); p <= 4; p++ {
		if !m.away[p] {
			out = append(out, p)
		}
	}
	return out
}

// lcCheckAll checks the invariants of the lifecycle and every player's view
// against the model and against what ApplyTable then does.
func lcCheckAll(t lsT, state engine.State, m *lcModel) {
	t.Helper()
	if engine.Empty(state) != m.over {
		t.Fatalf("Empty = %v with %d humans playing", engine.Empty(state), len(m.playing()))
	}
	if m.over != (len(m.playing()) == 0) {
		t.Fatalf("over = %v with %d humans playing", m.over, len(m.playing()))
	}
	g, _ := lcGameOf(state)
	progress := lcInProgress(state)

	// Each player holds at most one seat, as a human or as the original of an
	// AI, and the seats are the players' own in the order they sat down.
	owner := map[engine.PlayerID]int{}
	last := -1
	for i, o := range g.Seats {
		var h engine.Human
		switch o := o.(type) {
		case engine.Human:
			h = o
		case engine.AI:
			h = o.Original
			want := lcStandIn(engine.PlayerID(i + 1))
			want.Original = h
			if o != want {
				t.Fatalf("seat %d stand-in is %v, want %v", i, o, want)
			}
		case nil:
			t.Fatalf("seat %d is free in a started game", i)
		}
		if h.Player != 0 {
			if prev, dup := owner[h.Player]; dup {
				t.Fatalf("player %d holds seats %d and %d", h.Player, prev, i)
			}
			owner[h.Player] = i
		}
		p := engine.PlayerID(i + 1)
		if m.away[p] {
			ai, ok := g.Seats[i].(engine.AI)
			if !ok || ai.Original.Player != p {
				t.Fatalf("seat %d = %v, want a stand-in for player %d", i, g.Seats[i], p)
			}
		} else if hh, ok := g.Seats[i].(engine.Human); !ok || hh.Player != p {
			t.Fatalf("seat %d = %v, want player %d", i, g.Seats[i], p)
		}
		if h.Joined <= last {
			t.Fatalf("seat %d: seated-longest order broken (%d after %d)", i, h.Joined, last)
		}
		last = h.Joined
	}
	if host, ok := engine.HostOf(state); host != m.host || ok == m.over {
		t.Fatalf("HostOf = %d, %v, want %d", host, ok, m.host)
	}

	hands, hasHands := lcHands(state)
	for p := engine.PlayerID(0); p <= 5; p++ {
		playing := p >= 1 && p <= 4 && !m.away[p]
		away := p >= 1 && p <= 4 && m.away[p]
		viewer := engine.Spectator()
		if p != 0 {
			viewer = engine.ViewerFor(state, p)
		}
		v := engine.ViewFor(state, viewer)
		if p != 0 {
			if seat, ok := engine.SeatOf(state, p); ok != playing || (ok && seat != engine.Seat(p-1)) {
				t.Fatalf("SeatOf(%d) = %d, %v; playing = %v", p, seat, ok, playing)
			}
		}
		seat, sok := viewer.Seat()
		away2, aok := viewer.AwayFrom()
		if sok != playing || (sok && seat != engine.Seat(p-1)) {
			t.Fatalf("player %d: Seat() = %d, %v; playing = %v", p, seat, sok, playing)
		}
		if progress && (aok != away || (aok && away2 != engine.Seat(p-1))) {
			t.Fatalf("player %d: AwayFrom() = %d, %v; away = %v", p, away2, aok, away)
		}
		gv := lcGV(t, v)
		if gv.Viewer != viewer || gv.Host != g.Host || gv.Seats != g.Seats {
			t.Fatalf("player %d: view shows host %d seats %v", p, gv.Host, gv.Seats)
		}
		if wantBack := away && progress && !m.over; gv.CanTakeSeatBack != wantBack {
			t.Fatalf("player %d: CanTakeSeatBack = %v, want %v", p, gv.CanTakeSeatBack, wantBack)
		}
		if wantEnd := playing && progress && len(m.playing()) == 1; gv.LeaveDeletesGame != wantEnd {
			t.Fatalf("player %d: LeaveDeletesGame = %v, want %v", p, gv.LeaveDeletesGame, wantEnd)
		}

		// Nobody sees a hand but their own.
		hand := lcHandOf(v)
		if playing && hasHands {
			if !slices.Equal(hand, hands[p-1]) {
				t.Fatalf("player %d's hand %v, want %v", p, hand, hands[p-1])
			}
			if pv, ok := v.(engine.PlayingView); ok {
				for _, c := range pv.Playable {
					if !slices.Contains(hand, c) {
						t.Fatalf("player %d is offered %v, not in their hand", p, c)
					}
				}
			}
		} else if len(hand) != 0 || lcChoices(v) != 0 {
			t.Fatalf("player %d (not playing) sees a hand %v or %d choices", p, hand, lcChoices(v))
		}
		if p == 0 {
			continue
		}

		// But for the offer of their seat, someone who left sees what a
		// spectator does.
		if away && progress && !reflect.DeepEqual(lcAsSpectator(v), lcAsSpectator(engine.ViewFor(state, engine.Spectator()))) {
			t.Fatalf("player %d, who left, sees more than a spectator: %+v", p, v)
		}

		// The view's offers agree with what ApplyTable does.
		_, _, err := engine.ApplyTable(state, p, engine.TakeSeatBack{})
		if (err == nil) != gv.CanTakeSeatBack {
			t.Fatalf("player %d: CanTakeSeatBack = %v but TakeSeatBack gave %v", p, gv.CanTakeSeatBack, err)
		}
		next, _, err := engine.ApplyTable(state, p, engine.Leave{StandIn: lcStandIn(p)})
		if (err == nil) != (playing && progress) {
			t.Fatalf("player %d: Leave gave %v, playing = %v", p, err, playing)
		}
		if ends := err == nil && engine.Empty(next); ends != gv.LeaveDeletesGame {
			t.Fatalf("player %d: LeaveDeletesGame = %v but Leave gave phase %v, %v", p, gv.LeaveDeletesGame, next, err)
		}
	}
}

// lcRefusedOver checks that a game that is finished, or that no human is
// playing, refuses every leave and return, each with its own error.
func lcRefusedOver(t lsT, state engine.State) {
	t.Helper()
	finished := state.Phase() == engine.PhaseFinished
	if _, ok := engine.ToAct(state); ok == finished {
		t.Fatalf("a seat is to act = %v in phase %v", ok, state.Phase())
	}
	for p := engine.PlayerID(1); p <= 5; p++ {
		for _, a := range []engine.TableAction{engine.Leave{StandIn: lcStandIn(p)}, engine.TakeSeatBack{}} {
			err := lsRefused(t, state, p, a)
			_, over := errors.AsType[engine.GameOverError](err)
			_, closed := errors.AsType[engine.GameClosedError](err)
			if over != finished || closed == finished {
				t.Fatalf("player %d, %#v on a game in phase %v gave %v", p, a, state.Phase(), err)
			}
		}
	}
}

// Over random games in which players leave and return between moves, the
// lifecycle holds after every step. One case in four plays a whole game, which
// is slow; the others make a short run with many leaves and returns. A run
// may now and then play no whole game; the runs before and after it do.
func TestLifecycleSpecPropertyLeaveAndReturn(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		full := rapid.IntRange(0, 3).Draw(rt, "one case in four plays a game") == 0
		cardWeight, maxSteps := 3, 60
		if full {
			cardWeight, maxSteps = 8, 5000
		}
		rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(rt, "pick seed 1"), rapid.Uint64().Draw(rt, "pick seed 2")))
		state := lcGame(rt)
		m := &lcModel{away: map[engine.PlayerID]bool{}, host: 1}
		lcCheckAll(rt, state, m)

		for step := 0; step < maxSteps && lcInProgress(state); step++ {
			k := rapid.IntRange(0, 9).Draw(rt, "operation")
			if k < cardWeight {
				seat, ok := engine.ToAct(state)
				legal := engine.LegalActions(state)
				if !ok || len(legal) == 0 {
					rt.Fatalf("no move due in %T", state)
				}
				action := pick(rng, state, legal)
				next, _, err := engine.Apply(state, seat, action)
				if err != nil {
					rt.Fatalf("seat %d, legal %#v refused: %v", seat, action, err)
				}
				state = next
				if full && step%25 != 0 && lcInProgress(state) {
					continue
				}
			} else {
				p := engine.PlayerID(rapid.IntRange(1, 5).Draw(rt, "player"))
				if (k-cardWeight)%2 == 0 {
					state = lcTryLeave(rt, state, m, p)
				} else {
					state = lcTryReturn(rt, state, m, p)
				}
			}
			lcCheckAll(rt, state, m)
			if m.over {
				lcRefusedOver(rt, state)
				return
			}
		}
		lcCheckAll(rt, state, m)
		if state.Phase() == engine.PhaseFinished {
			lcRefusedOver(rt, state)
		}
	})
}

// The property above seldom leaves and plays to the end in one case, so a
// finished game with a stand-in in it is checked here in every run.
func TestLifecycleSpecAFinishedGameRefusesLeaveAndReturn(t *testing.T) {
	t.Parallel()
	state := lcGame(t)
	m := &lcModel{away: map[engine.PlayerID]bool{}, host: 1}
	state = lcTryLeave(t, state, m, 2)
	state = lcAdvance(t, state, func(s engine.State) bool { return s.Phase() == engine.PhaseFinished })
	lcCheckAll(t, state, m)
	lcRefusedOver(t, state)
}

func lcTryLeave(t lsT, state engine.State, m *lcModel, p engine.PlayerID) engine.State {
	t.Helper()
	next, events, err := engine.ApplyTable(state, p, engine.Leave{StandIn: lcStandIn(p)})
	if p > 4 || m.away[p] {
		if err == nil || !isRuleError(err) || next != nil || events != nil {
			t.Fatalf("player %d (not playing) leaving gave %v, %v, %v", p, next, events, err)
		}
		if _, ok := errors.AsType[engine.NotSeatedError](err); p > 4 && !ok {
			t.Fatalf("a stranger leaving gave %T", err)
		}
		return state
	}
	if err != nil {
		t.Fatalf("player %d leaving: %v", p, err)
	}
	wantEvents := []engine.Event{engine.PlayerLeft{}}
	if p == m.host {
		wantEvents = append(wantEvents, engine.HostChanged{})
	}
	if !slices.Equal(events, wantEvents) {
		t.Fatalf("player %d left: events %v, want %v", p, events, wantEvents)
	}
	m.away[p] = true
	playing := m.playing()
	switch {
	case len(playing) == 0:
		m.over, m.host = true, 0
	case p == m.host:
		m.host = playing[0]
	}
	if !reflect.DeepEqual(lcSansTable(next), lcSansTable(state)) {
		t.Fatalf("player %d leaving changed more than the seating", p)
	}
	return next
}

func lcTryReturn(t lsT, state engine.State, m *lcModel, p engine.PlayerID) engine.State {
	t.Helper()
	next, events, err := engine.ApplyTable(state, p, engine.TakeSeatBack{})
	if p > 4 || !m.away[p] {
		if err == nil || !isRuleError(err) || next != nil || events != nil {
			t.Fatalf("player %d (not away) returning gave %v, %v, %v", p, next, events, err)
		}
		if p > 4 {
			if _, ok := errors.AsType[engine.NoSeatToTakeBackError](err); !ok {
				t.Fatalf("a stranger returning gave %T", err)
			}
		} else if _, ok := errors.AsType[engine.AlreadySeatedError](err); !ok {
			t.Fatalf("a seated player returning gave %T", err)
		}
		return state
	}
	if err != nil {
		t.Fatalf("player %d returning: %v", p, err)
	}
	if !slices.Equal(events, []engine.Event{engine.PlayerReturned{}}) {
		t.Fatalf("player %d returned: events %v", p, events)
	}
	m.away[p] = false
	if !reflect.DeepEqual(lcSansTable(next), lcSansTable(state)) {
		t.Fatalf("player %d returning changed more than the seating", p)
	}
	return next
}
