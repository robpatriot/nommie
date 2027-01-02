package engine_test

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
)

// Properties of views over the states of whole random games. The expected
// side is built from the state's own public fields, the rules in
// docs/game-rules.md and what each viewer may see, not from the views.

var (
	cardType = reflect.TypeFor[engine.Card]()
)

// walkView visits every value reachable from v, at any depth, including
// unexported fields. It collects each Card and reports each Seed or byte
// array or slice of the seed's length whose content equals seed.
func walkView(v reflect.Value, seed engine.Seed, cards *[]engine.Card, leaks *[]string, path string) {
	switch {
	case !v.IsValid():
		return
	case v.Type() == cardType:
		*cards = append(*cards, engine.Card{
			Rank: engine.Rank(v.Field(0).Uint()),
			Suit: engine.Suit(v.Field(1).Uint()),
		})
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkView(v.Elem(), seed, cards, leaks, path)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			name := v.Type().Field(i).Name
			into := cards
			if name == "LastTrick" {
				// The cards of an earlier round's trick are public, and say
				// nothing of this round's hands: the same card may have been
				// dealt again and be hidden now. checkPublic compares the
				// trick with the state's.
				into = new([]engine.Card)
			}
			walkView(v.Field(i), seed, into, leaks, path+"."+name)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			walkView(it.Key(), seed, cards, leaks, path+"[key]")
			walkView(it.Value(), seed, cards, leaks, path+"[value]")
		}
	case reflect.Array, reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 && v.Len() == len(seed) {
			b := make([]byte, v.Len())
			for i := range b {
				b[i] = byte(v.Index(i).Uint())
			}
			if bytes.Equal(b, seed[:]) {
				*leaks = append(*leaks, path)
			}
		}
		for i := range v.Len() {
			walkView(v.Index(i), seed, cards, leaks, path+"[]")
		}
	case reflect.String:
		if strings.Contains(v.String(), string(seed[:])) {
			*leaks = append(*leaks, path)
		}
	case reflect.Invalid, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.Chan, reflect.Func, reflect.UnsafePointer:
		// Scalars hold neither a card nor the seed.
	}
}

// facts is what a state publicly and privately holds, read from its fields.
type facts struct {
	seed   engine.Seed
	hands  engine.Hands
	public []engine.Card // played to the current trick or a completed trick
}

func factsOf(t *rapid.T, state engine.State) facts {
	var f facts
	switch s := state.(type) {
	case engine.Pregame:
		t.Fatalf("a game played by AI players alone is in phase %v", state.Phase())
	case engine.Bidding:
		f.seed, f.hands = s.Seed, s.Hands
	case engine.TrumpSelection:
		f.seed, f.hands = s.Seed, s.Hands
	case engine.Playing:
		f.seed, f.hands = s.Seed, s.Hands
		for _, tr := range s.Tricks {
			f.public = append(f.public, tr.Cards[:]...)
		}
		f.public = append(f.public, s.Plays...)
	case engine.Finished:
		f.seed = s.Seed
	default:
		t.Fatalf("unknown state %T", state)
	}
	return f
}

func sortedCards(cs []engine.Card) []engine.Card {
	out := slices.Clone(cs)
	slices.SortFunc(out, func(a, b engine.Card) int {
		if a.Suit != b.Suit {
			return int(a.Suit) - int(b.Suit)
		}
		return int(a.Rank) - int(b.Rank)
	})
	return out
}

// viewParts pulls the round part and the action-offering fields out of a view.
type viewParts struct {
	round   *engine.RoundView
	game    engine.GameView
	actions []engine.Action // what the view offers the viewer
}

func partsOf(t *rapid.T, v engine.View) viewParts {
	var p viewParts
	switch w := v.(type) {
	case engine.PregameView:
		t.Fatalf("a game in play has a view of phase %v", v.Phase())
	case engine.BiddingView:
		p.round, p.game = &w.RoundView, w.GameView
		for _, o := range w.Options {
			if o.Reason == 0 {
				p.actions = append(p.actions, engine.Bid{Tricks: o.Tricks})
			}
		}
	case engine.TrumpSelectionView:
		p.round, p.game = &w.RoundView, w.GameView
		for _, c := range w.Choices {
			p.actions = append(p.actions, engine.ChooseTrump{Trump: c})
		}
	case engine.PlayingView:
		p.round, p.game = &w.RoundView, w.GameView
		for _, c := range w.Playable {
			p.actions = append(p.actions, engine.PlayCard{Card: c})
		}
	case engine.FinishedView:
		p.game = w.GameView
	default:
		t.Fatalf("unknown view %T", v)
	}
	return p
}

// publicPart returns the view with everything that depends on the viewer
// cleared, so that views of one state can be compared.
func publicPart(t *rapid.T, v engine.View) engine.View {
	switch w := v.(type) {
	case engine.PregameView:
		t.Fatalf("a game in play has a view of phase %v", v.Phase())
	case engine.BiddingView:
		w.Viewer, w.Hand, w.Options = engine.Viewer{}, nil, nil
		return w
	case engine.TrumpSelectionView:
		w.Viewer, w.Hand, w.Choices = engine.Viewer{}, nil, nil
		return w
	case engine.PlayingView:
		w.Viewer, w.Hand, w.Playable = engine.Viewer{}, nil, nil
		return w
	case engine.FinishedView:
		w.Viewer = engine.Viewer{}
		return w
	}
	t.Fatalf("unknown view %T", v)
	return nil
}

// checkPublic compares the public part of a view with the state it was made
// from. Values the rules define (who bid in what order, the hand size, tricks
// won) are worked out here from the rules, not read from the engine.
func checkPublic(t *rapid.T, state engine.State, view engine.View) {
	game := func(want engine.Game, got engine.GameView) {
		var totals [engine.Seats]int
		for _, r := range want.Completed {
			for s, score := range r.Scores {
				totals[s] += score
			}
		}
		var results []engine.RoundResult
		for i, round := range got.Completed {
			results = append(results, round.RoundResult)
			if round.Number != i+1 || round.HandSize != specHandSizes[i] {
				t.Fatalf("completed round %d is shown as round %d of %d cards", i+1, round.Number, round.HandSize)
			}
			for s := range engine.Seats {
				if round.Made[s] != (round.Tricks[s] == round.Bids[s]) {
					t.Fatalf("round %d seat %d: Made %t, bid %d, tricks %d", i+1, s, round.Made[s], round.Bids[s], round.Tricks[s])
				}
			}
		}
		if !reflect.DeepEqual(results, want.Completed) || got.Totals != totals {
			t.Fatalf("view has completed rounds %+v and totals %v; state has %+v, totals %v",
				results, got.Totals, want.Completed, totals)
		}
		if !reflect.DeepEqual(got.LastTrick, want.LastTrick) {
			t.Fatalf("view has last trick %+v, state has %+v", got.LastTrick, want.LastTrick)
		}
		if got.LastTrick != nil && got.LastTrick == want.LastTrick {
			t.Fatalf("the view's last trick is the state's own, not a copy")
		}
	}
	round := func(want engine.Round, got engine.RoundView) {
		if got.Number != want.Number || got.Dealer != want.Dealer || got.HandSize != specHandSizes[want.Number-1] {
			t.Fatalf("view shows round %d, dealer %d, hand size %d; state is round %d, dealer %d, hand size %d",
				got.Number, got.Dealer, got.HandSize, want.Number, want.Dealer, specHandSizes[want.Number-1])
		}
	}
	switch s := state.(type) {
	case engine.Pregame:
		t.Fatalf("a game played by AI players alone is in phase %v", state.Phase())
	case engine.Bidding:
		v := view.(engine.BiddingView)
		game(s.Game, v.GameView)
		round(s.Round, v.RoundView)
		// The seat left of the dealer bids first, then clockwise.
		var bids []engine.SeatBid
		for i, tricks := range s.Bids {
			bids = append(bids, engine.SeatBid{Seat: seatAt(s.Dealer, 1+i), Tricks: tricks})
		}
		if !slices.Equal(v.Bids, bids) {
			t.Fatalf("bidding view shows bids %+v, want %+v", v.Bids, bids)
		}
	case engine.TrumpSelection:
		v := view.(engine.TrumpSelectionView)
		game(s.Game, v.GameView)
		round(s.Round, v.RoundView)
		if v.Bids != s.Bids {
			t.Fatalf("trump selection view shows bids %v, state has %v", v.Bids, s.Bids)
		}
	case engine.Playing:
		v := view.(engine.PlayingView)
		game(s.Game, v.GameView)
		round(s.Round, v.RoundView)
		var won [engine.Seats]int
		for _, trick := range s.Tricks {
			won[trick.Winner]++
		}
		if v.Bids != s.Bids || v.Trump != s.Trump || v.Leader != s.Leader || v.TricksWon != won ||
			!slices.Equal(v.Tricks, s.Tricks) || !slices.Equal(v.Plays, s.Plays) {
			t.Fatalf("playing view %+v does not match state %+v", v, s)
		}
	case engine.Finished:
		v := view.(engine.FinishedView)
		game(s.Game, v.GameView)
		if !slices.Equal(v.Winners, s.Winners()) {
			t.Fatalf("finished view shows winners %v, state has %v", v.Winners, s.Winners())
		}
	default:
		t.Fatalf("unknown state %T", state)
	}
}

func checkViews(t *rapid.T, state engine.State) {
	f := factsOf(t, state)
	toAct, active := engine.ToAct(state)
	legal := engine.LegalActions(state)

	viewers := []engine.Viewer{engine.Spectator()}
	for s := range engine.Seats {
		viewers = append(viewers, engine.SeatViewer(engine.Seat(s)))
	}

	publicSet := map[engine.Card]bool{}
	for _, c := range f.public {
		publicSet[c] = true
	}

	var reference engine.View
	for _, viewer := range viewers {
		seat, seated := viewer.Seat()
		view := engine.ViewFor(state, viewer)
		if view == nil {
			t.Fatalf("nil view of %T for %+v", state, viewer)
		}
		if view.Phase() != state.Phase() {
			t.Fatalf("view phase %v, state phase %v", view.Phase(), state.Phase())
		}
		checkPublic(t, state, view)
		p := partsOf(t, view)
		if p.game.Viewer != viewer {
			t.Fatalf("view is for %+v, asked for %+v", p.game.Viewer, viewer)
		}

		// No seed anywhere, and which cards the view shows.
		var cards []engine.Card
		var leaks []string
		walkView(reflect.ValueOf(view), f.seed, &cards, &leaks, "view")
		if len(leaks) > 0 {
			t.Fatalf("%T for %+v contains the seed at %v", view, viewer, leaks)
		}
		var own []engine.Card
		if seated {
			own = f.hands[seat]
		}
		for _, c := range cards {
			if publicSet[c] || slices.Contains(own, c) {
				continue
			}
			t.Fatalf("%T for %+v shows %v, which is neither public nor the viewer's own", view, viewer, c)
		}
		for s := range engine.Seats {
			if seated && engine.Seat(s) == seat {
				continue
			}
			for _, c := range f.hands[s] {
				if slices.Contains(cards, c) {
					t.Fatalf("%T for %+v shows %v from seat %d's hand", view, viewer, c, s)
				}
			}
		}

		if p.round != nil {
			if seated {
				if !slices.Equal(sortedCards(p.round.Hand), sortedCards(f.hands[seat])) || len(p.round.Hand) != len(f.hands[seat]) {
					t.Fatalf("seat %d sees hand %v, holds %v", seat, p.round.Hand, f.hands[seat])
				}
			} else if len(p.round.Hand) != 0 {
				t.Fatalf("spectator sees a hand %v", p.round.Hand)
			}
			for s := range engine.Seats {
				if p.round.CardsHeld[s] != len(f.hands[s]) {
					t.Fatalf("view says seat %d holds %d cards, it holds %d", s, p.round.CardsHeld[s], len(f.hands[s]))
				}
			}
			if active && p.round.ToAct != toAct {
				t.Fatalf("view says seat %d to act, want %d", p.round.ToAct, toAct)
			}
		}

		// Legal actions: the seat to act sees exactly the engine's, others none.
		if active && seated && seat == toAct {
			sameActions(t, "view actions", p.actions, legal)
		} else if len(p.actions) != 0 {
			t.Fatalf("viewer %+v is not to act (seat %d) but is offered %v", viewer, toAct, p.actions)
		}
		if bv, ok := view.(engine.BiddingView); ok && (!active || !seated || seat != toAct) && len(bv.Options) != 0 {
			t.Fatalf("bid options offered to a viewer who is not to act")
		}

		// The public part is the same for every viewer.
		pub := publicPart(t, view)
		if reference == nil {
			reference = pub
		} else if !reflect.DeepEqual(pub, reference) {
			t.Fatalf("public part differs between viewers\n %+v\n %+v", pub, reference)
		}
	}
}

// TestViewsOfWholeGames checks every viewer's view of every state passed
// through in random whole games.
func TestViewsOfWholeGames(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		// Five views of every state would make this the slowest test in the
		// package. One state in four still covers thousands, of every phase;
		// the finished state is always checked.
		states := 0
		playGame(t, func(state engine.State, _ engine.Seat, _ []engine.Action) {
			states++
			if _, finished := state.(engine.Finished); finished || states%4 == 0 {
				checkViews(t, state)
			}
		})
	})
}
