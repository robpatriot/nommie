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

// Whole-game properties. The expected side of each check is written from
// docs/game-rules.md; nothing is taken from the engine's own Tricks, Scores,
// Winner or Winners values.

// specHandSizes is the hand size of each round, from the rules document.
var specHandSizes = [engine.Rounds]int{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

// aiSeats is a table of four AI players, for a game with no pregame.
var aiSeats = [engine.Seats]engine.Occupant{engine.AI{}, engine.AI{}, engine.AI{}, engine.AI{}}

// move is one accepted action and what the engine returned for it.
type move struct {
	before engine.State
	seat   engine.Seat
	legal  []engine.Action
	action engine.Action
	after  engine.State
	events []engine.Event
}

type game struct {
	seed  engine.Seed
	start engine.Bidding
	moves []move
	final engine.State
}

func drawSeed(t *rapid.T) engine.Seed {
	n := len(engine.Seed{})
	b := rapid.SliceOfN(rapid.Byte(), n, n).Draw(t, "seed")
	var seed engine.Seed
	copy(seed[:], b)
	return seed
}

// pick chooses a legal action at random. Bidding favours 0 so that games reach
// the zero-bid limit often.
func pick(rng *rand.Rand, state engine.State, legal []engine.Action) engine.Action {
	if _, ok := state.(engine.Bidding); ok && rng.IntN(2) == 0 {
		if zero := (engine.Bid{Tricks: 0}); slices.Contains(legal, engine.Action(zero)) {
			return zero
		}
	}
	return legal[rng.IntN(len(legal))]
}

// playGame plays a random game to the end, choosing among LegalActions. visit,
// when not nil, sees every state, including the final one, before the move.
func playGame(t *rapid.T, visit func(state engine.State, toAct engine.Seat, legal []engine.Action)) game {
	t.Helper()
	g := game{seed: drawSeed(t)}
	rng := rand.New(rand.NewPCG(rapid.Uint64().Draw(t, "pick seed 1"), rapid.Uint64().Draw(t, "pick seed 2")))

	start, _, err := engine.StartWithoutPregame(g.seed, aiSeats)
	if err != nil {
		t.Fatalf("StartWithoutPregame: %v", err)
	}
	g.start = start
	var state engine.State = start
	for step := 0; ; step++ {
		if step > 5000 {
			t.Fatalf("game not finished after %d moves", step)
		}
		seat, ok := engine.ToAct(state)
		legal := engine.LegalActions(state)
		if visit != nil {
			visit(state, seat, legal)
		}
		if !ok {
			if len(legal) != 0 {
				t.Fatalf("finished game offers %d legal actions", len(legal))
			}
			break
		}
		if len(legal) == 0 {
			t.Fatalf("step %d: seat %d to act with no legal action", step, seat)
		}
		action := pick(rng, state, legal)
		next, events, err := engine.Apply(state, seat, action)
		if err != nil {
			t.Fatalf("step %d: legal action %#v refused: %v", step, action, err)
		}
		g.moves = append(g.moves, move{state, seat, legal, action, next, events})
		state = next
	}
	g.final = state
	return g
}

func sameActions(t *rapid.T, what string, got, want []engine.Action) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d legal actions, want %d\n got %v\nwant %v", what, len(got), len(want), got, want)
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Fatalf("%s: legal actions lack %#v\n got %v", what, w, got)
		}
	}
}

func specTrumpSuit(tr engine.Trump) (engine.Suit, bool) {
	switch tr {
	case engine.TrumpClubs:
		return engine.Clubs, true
	case engine.TrumpDiamonds:
		return engine.Diamonds, true
	case engine.TrumpHearts:
		return engine.Hearts, true
	case engine.TrumpSpades:
		return engine.Spades, true
	case engine.NoTrumps:
		return 0, false
	}
	return 0, false
}

// specTrickWinner returns the index into plays (in order played) of the winner:
// the highest trump if any trump was played, else the highest of the lead suit.
func specTrickWinner(plays [engine.Seats]engine.Card, trump engine.Suit, hasTrump bool) int {
	best := 0
	for i := 1; i < len(plays); i++ {
		c, b := plays[i], plays[best]
		switch {
		case c.Suit == b.Suit:
			if c.Rank > b.Rank {
				best = i
			}
		case hasTrump && c.Suit == trump:
			best = i
		}
	}
	return best
}

func seatAt(dealer engine.Seat, offset int) engine.Seat {
	return engine.Seat((int(dealer) + offset) % engine.Seats)
}

// audit replays the record of a finished game against the rules document.
func audit(t *rapid.T, g game) {
	t.Helper()
	fin, ok := g.final.(engine.Finished)
	if !ok {
		t.Fatalf("final state is %T, want Finished", g.final)
	}
	if len(fin.Completed) != engine.Rounds {
		t.Fatalf("game finished with %d completed rounds, want %d", len(fin.Completed), engine.Rounds)
	}
	if g.start.Number != 1 {
		t.Fatalf("game starts at round %d", g.start.Number)
	}

	// The last trick of the round completed most recently, which every state
	// carries until the next round completes.
	var lastTrick *engine.Trick
	checkLastTrick := func(state engine.State) {
		if got, _ := lcGameOf(state); !reflect.DeepEqual(got.LastTrick, lastTrick) {
			t.Fatalf("the last trick of %T is %+v, want %+v", state, got.LastTrick, lastTrick)
		}
	}

	next := 0
	take := func() move {
		if next >= len(g.moves) {
			t.Fatalf("game ended early: ran out of moves at index %d", next)
		}
		m := g.moves[next]
		next++
		checkLastTrick(m.before)
		return m
	}

	dealer := g.start.Dealer
	var zeros [engine.Seats]int // consecutive rounds of a 0 bid, up to the last round
	var totals [engine.Seats]int

	for round := range engine.Rounds {
		hs := specHandSizes[round]
		result := fin.Completed[round]

		// Bidding: the seat left of the dealer first, the dealer last.
		var bids [engine.Seats]int
		sum := 0
		for k := range engine.Seats {
			m := take()
			seat := seatAt(dealer, 1+k)
			if m.seat != seat {
				t.Fatalf("round %d bid %d: seat %d acted, want %d", round+1, k, m.seat, seat)
			}
			if k == 0 {
				b, ok := m.before.(engine.Bidding)
				if !ok {
					t.Fatalf("round %d starts in %T, want Bidding", round+1, m.before)
				}
				if b.Number != round+1 {
					t.Fatalf("round number %d, want %d", b.Number, round+1)
				}
				if b.Dealer != dealer {
					t.Fatalf("round %d dealer %d, want %d (clockwise rotation)", round+1, b.Dealer, dealer)
				}
				seen := map[engine.Card]bool{}
				for s := range engine.Seats {
					if len(b.Hands[s]) != hs {
						t.Fatalf("round %d seat %d dealt %d cards, want %d", round+1, s, len(b.Hands[s]), hs)
					}
					for _, c := range b.Hands[s] {
						if !c.Valid() || seen[c] {
							t.Fatalf("round %d: invalid or duplicated card %v", round+1, c)
						}
						seen[c] = true
					}
				}
			}
			bid, ok := m.action.(engine.Bid)
			if !ok {
				t.Fatalf("round %d bid %d: action is %T", round+1, k, m.action)
			}
			if bid.Tricks < 0 || bid.Tricks > hs {
				t.Fatalf("round %d: accepted bid %d outside 0..%d", round+1, bid.Tricks, hs)
			}
			if k == engine.Seats-1 && sum+bid.Tricks == hs {
				t.Fatalf("round %d: dealer's bid %d makes the bids sum to the hand size %d", round+1, bid.Tricks, hs)
			}
			if zeros[seat] >= 3 && bid.Tricks == 0 {
				t.Fatalf("round %d: seat %d bid 0 after three rounds of 0", round+1, seat)
			}
			var want []engine.Action
			for b := 0; b <= hs; b++ {
				if k == engine.Seats-1 && sum+b == hs {
					continue
				}
				if zeros[seat] >= 3 && b == 0 {
					continue
				}
				want = append(want, engine.Bid{Tricks: b})
			}
			sameActions(t, "bidding", m.legal, want)
			bids[seat] = bid.Tricks
			sum += bid.Tricks
		}
		for s := range engine.Seats {
			if bids[s] == 0 {
				zeros[s]++
			} else {
				zeros[s] = 0
			}
		}

		// Trump: the highest bid, the earliest bidder among equals.
		chooser := seatAt(dealer, 1)
		for k := 2; k <= engine.Seats; k++ {
			if s := seatAt(dealer, k); bids[s] > bids[chooser] {
				chooser = s
			}
		}
		m := take()
		if m.seat != chooser {
			t.Fatalf("round %d: seat %d chose trump, want %d (bids %v, dealer %d)", round+1, m.seat, chooser, bids, dealer)
		}
		choice, ok := m.action.(engine.ChooseTrump)
		if !ok {
			t.Fatalf("round %d: trump action is %T", round+1, m.action)
		}
		var wantTrumps []engine.Action
		for tr := engine.TrumpClubs; tr <= engine.NoTrumps; tr++ {
			wantTrumps = append(wantTrumps, engine.ChooseTrump{Trump: tr})
		}
		sameActions(t, "trump selection", m.legal, wantTrumps)
		trumpSuit, hasTrump := specTrumpSuit(choice.Trump)

		// Play: the seat left of the dealer leads; each winner leads next.
		leader := seatAt(dealer, 1)
		var won [engine.Seats]int
		for trick := range hs {
			var plays [engine.Seats]engine.Card
			played := engine.Trick{Leader: leader}
			for p := range engine.Seats {
				m := take()
				seat := seatAt(leader, p)
				if m.seat != seat {
					t.Fatalf("round %d trick %d play %d: seat %d acted, want %d", round+1, trick+1, p, m.seat, seat)
				}
				pc, ok := m.action.(engine.PlayCard)
				if !ok {
					t.Fatalf("round %d trick %d: action is %T", round+1, trick+1, m.action)
				}
				playing, ok := m.before.(engine.Playing)
				if !ok {
					t.Fatalf("round %d trick %d: state is %T, want Playing", round+1, trick+1, m.before)
				}
				hand := playing.Hands[seat]
				if len(hand) != hs-trick {
					t.Fatalf("round %d trick %d: seat %d holds %d cards, want %d", round+1, trick+1, seat, len(hand), hs-trick)
				}
				if !slices.Contains(hand, pc.Card) {
					t.Fatalf("round %d trick %d: seat %d played %v not in hand", round+1, trick+1, seat, pc.Card)
				}
				var wantLegal []engine.Action
				for _, c := range hand {
					if p == 0 || !slices.ContainsFunc(hand, func(x engine.Card) bool { return x.Suit == plays[0].Suit }) || c.Suit == plays[0].Suit {
						wantLegal = append(wantLegal, engine.PlayCard{Card: c})
					}
				}
				sameActions(t, "play", m.legal, wantLegal)
				plays[p], played.Cards[seat] = pc.Card, pc.Card
			}
			leader = seatAt(leader, specTrickWinner(plays, trumpSuit, hasTrump))
			won[leader]++
			if trick == hs-1 {
				played.Winner = leader
				lastTrick = &played
			}
		}

		// Score the round.
		var scores [engine.Seats]int
		tricksTotal := 0
		for s := range engine.Seats {
			scores[s] = won[s]
			if won[s] == bids[s] {
				scores[s] += 10 // the bonus in the rules, not the engine's constant
			}
			totals[s] += scores[s]
			tricksTotal += result.Tricks[s]
		}
		if tricksTotal != hs {
			t.Fatalf("round %d: engine's tricks add up to %d, want %d", round+1, tricksTotal, hs)
		}
		if result.Dealer != dealer || result.Bids != bids || result.Trump != choice.Trump {
			t.Fatalf("round %d result %+v does not match dealer %d, bids %v, trump %v", round+1, result, dealer, bids, choice.Trump)
		}
		if result.Tricks != won {
			t.Fatalf("round %d: tricks won %v, recomputed %v", round+1, result.Tricks, won)
		}
		if result.Scores != scores {
			t.Fatalf("round %d: scores %v, recomputed %v", round+1, result.Scores, scores)
		}
		dealer = dealer.Next()
	}
	checkLastTrick(fin)
	if next != len(g.moves) {
		t.Fatalf("%d moves after the last round", len(g.moves)-next)
	}

	if got := fin.Totals(); got != totals {
		t.Fatalf("final totals %v, recomputed %v", got, totals)
	}
	best := slices.Max(totals[:])
	var winners []engine.Seat
	for s, v := range totals {
		if v == best {
			winners = append(winners, engine.Seat(s))
		}
	}
	if got := fin.Winners(); !slices.Equal(got, winners) {
		t.Fatalf("winners %v, recomputed %v from totals %v", got, winners, totals)
	}

	last := g.moves[len(g.moves)-1].events
	var finished []engine.GameFinished
	for _, e := range last {
		if gf, ok := e.(engine.GameFinished); ok {
			finished = append(finished, gf)
		}
	}
	if len(finished) != 1 {
		t.Fatalf("last move produced %d GameFinished events, want 1", len(finished))
	}
	if finished[0].Totals != totals || !slices.Equal(finished[0].Winners, winners) {
		t.Fatalf("GameFinished %+v, recomputed totals %v winners %v", finished[0], totals, winners)
	}
}

// TestWholeGames plays random games and makes three checks on each: that
// LegalActions and Apply agree at the states passed through, that the game
// followed the rules, and that replaying its actions reproduces it.
//
// One game passes through every round and hand size, so the few dozen games
// of one run reach the rare situations many times.
func TestWholeGames(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		g := playGame(t, legalActionsProbe(t))
		audit(t, g)
		replay(t, g)
	})
}

// candidates is every action worth trying for a round of hand size hs: bids
// from -1 to hs+1, every trump value from 0 to 6, every one of the 52 cards,
// and the zero card.
func candidates(hs int) []engine.Action {
	var out []engine.Action
	for b := -1; b <= hs+1; b++ {
		out = append(out, engine.Bid{Tricks: b})
	}
	for tr := 0; tr <= 6; tr++ {
		out = append(out, engine.ChooseTrump{Trump: engine.Trump(tr)})
	}
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		for rank := engine.Two; rank <= engine.Ace; rank++ {
			out = append(out, engine.PlayCard{Card: engine.Card{Rank: rank, Suit: suit}})
		}
	}
	return append(out, engine.PlayCard{})
}

func roundHandSize(state engine.State) int {
	switch s := state.(type) {
	case engine.Bidding:
		return specHandSizes[s.Number-1]
	case engine.TrumpSelection:
		return specHandSizes[s.Number-1]
	case engine.Playing:
		return specHandSizes[s.Number-1]
	case engine.Pregame, engine.Finished:
	}
	return 0
}

func isRuleError(err error) bool {
	var re engine.RuleError
	return errors.As(err, &re)
}

// legalActionsProbe returns a visitor for playGame that checks, at the states
// it is shown, that Apply accepts exactly the actions LegalActions offers.
func legalActionsProbe(t *rapid.T) func(engine.State, engine.Seat, []engine.Action) {
	cardStates := 0
	return func(state engine.State, toAct engine.Seat, legal []engine.Action) {
		// Card play is most of a game. Probing one such state in three
		// keeps the run short and still covers thousands of them.
		if _, playing := state.(engine.Playing); playing {
			cardStates++
			if cardStates%3 != 0 {
				return
			}
		}
		_, active := engine.ToAct(state)
		for _, seat := range []engine.Seat{0, 1, 2, 3} {
			if active && seat == toAct {
				continue
			}
			// A seat that is not to act is refused, even with an action
			// that is legal for the seat to act.
			probes := legal
			if !active {
				probes = candidates(0)[:3]
			}
			if len(probes) > 3 {
				probes = []engine.Action{probes[0], probes[len(probes)-1]}
			}
			for _, a := range probes {
				next, events, err := engine.Apply(state, seat, a)
				if err == nil {
					t.Fatalf("seat %d (to act: %d) had %#v accepted in %T", seat, toAct, a, state)
				}
				if !isRuleError(err) || next != nil || events != nil {
					t.Fatalf("seat %d: %#v gave state %v, events %v, error %v", seat, a, next, events, err)
				}
				if active {
					var oot engine.OutOfTurnError
					if !errors.As(err, &oot) || oot.ToAct != toAct {
						t.Fatalf("seat %d: error %v, want OutOfTurnError for seat %d", seat, err, toAct)
					}
				}
			}
		}
		if !active {
			return
		}
		for _, a := range candidates(roundHandSize(state)) {
			next, _, err := engine.Apply(state, toAct, a)
			if slices.Contains(legal, a) {
				if err != nil || next == nil {
					t.Fatalf("offered %#v refused in %T: %v", a, state, err)
				}
			} else if err == nil || !isRuleError(err) {
				t.Fatalf("not offered %#v in %T: error %v, want a RuleError", a, state, err)
			}
		}
	}
}

// replay applies the game's recorded actions again from its seed and checks
// that the same states and events come back.
func replay(t *rapid.T, g game) {
	start, _, err := engine.StartWithoutPregame(g.seed, aiSeats)
	if err != nil {
		t.Fatalf("StartWithoutPregame: %v", err)
	}
	if !reflect.DeepEqual(start, g.start) {
		t.Fatalf("StartWithoutPregame gave a different first state from the same seed")
	}
	var state engine.State = start
	for i, m := range g.moves {
		next, events, err := engine.Apply(state, m.seat, m.action)
		if err != nil {
			t.Fatalf("replay move %d: %v", i, err)
		}
		if !reflect.DeepEqual(events, m.events) {
			t.Fatalf("replay move %d (%#v by seat %d) gave different events", i, m.action, m.seat)
		}
		// Comparing whole states is slow and they grow through the game,
		// so compare when a trick or round ends and at intervals between.
		if (len(events) > 1 || i%5 == 0) && !reflect.DeepEqual(next, m.after) {
			t.Fatalf("replay move %d (%#v by seat %d) differs from the original", i, m.action, m.seat)
		}
		state = next
	}
	if !reflect.DeepEqual(state, g.final) {
		t.Fatalf("replayed final state differs from the original")
	}
}
