package reckoner

import (
	"math"
	"math/rand/v2"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

// everyCard is the deck, by suit and then rank.
func everyCard() []engine.Card {
	var all []engine.Card
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		for rank := engine.Two; rank <= engine.Ace; rank++ {
			all = append(all, engine.Card{Rank: rank, Suit: suit})
		}
	}
	return all
}

func aiSeats() [engine.Seats]engine.Occupant {
	var seats [engine.Seats]engine.Occupant
	for i := range seats {
		seats[i] = engine.AI{}
	}
	return seats
}

// gameStates plays a whole game through the engine alone, making at each
// state one of its legal actions at random, and returns every state from the
// start to the end.
func gameStates(tb testing.TB, seed engine.Seed) []engine.State {
	tb.Helper()
	start, _, err := engine.StartWithoutPregame(seed, aiSeats())
	if err != nil {
		tb.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(uint64(seed[0]), 0))
	var state engine.State = start
	states := []engine.State{state}
	for state.Phase() != engine.PhaseFinished {
		seat, due := engine.ToAct(state)
		if !due {
			tb.Fatalf("no seat to act in phase %v", state.Phase())
		}
		legal := engine.LegalActions(state)
		next, _, err := engine.Apply(state, seat, legal[rng.IntN(len(legal))])
		if err != nil {
			tb.Fatalf("legal action refused in phase %v: %v", state.Phase(), err)
		}
		state = next
		states = append(states, state)
	}
	return states
}

// twoCardDeal is a seat holding the king of spades and the two of clubs at the
// deal of a round of two cards: 44 cards undealt, 50 unseen.
func twoCardDeal(trump engine.Trump) table {
	hand := toolkit.Of([]engine.Card{{Rank: engine.King, Suit: engine.Spades}, {Rank: engine.Two, Suit: engine.Clubs}}...)
	return table{toolkit.AtDeal(0, hand, 2, trump)}
}

func TestWorkedExampleAtTheDeal(t *testing.T) {
	t.Parallel()
	king := engine.Card{Rank: engine.King, Suit: engine.Spades}
	tb := twoCardDeal(engine.NoTrumps)
	if got := tb.UnseenAbove(king); got != 1 {
		t.Fatalf("unseenAbove(king) = %d, want 1", got)
	}
	// One unseen higher card among 50 places, and the opponent holds two of
	// them: 1 - C(49,2)/C(50,2) = 1 - 1176/1225.
	if got, want := tb.holdsAbove(1, king), 0.04; !near(got, want) {
		t.Fatalf("holdsAbove = %v, want %v", got, want)
	}
	if got, want := tb.canBeat(1, king, engine.Spades), 0.04; !near(got, want) {
		t.Fatalf("canBeat with no trumps = %v, want %v", got, want)
	}
	if got := tb.holdsTrump(1); got != 0 {
		t.Fatalf("holdsTrump with no trumps = %v, want 0", got)
	}
	// 12 unseen spades: no spade in two cards is C(38,2)/C(50,2) = 703/1225.
	if got, want := tb.voidChance(1, engine.Spades), 703.0/1225; !near(got, want) {
		t.Fatalf("voidChance = %v, want %v", got, want)
	}

	hearts := twoCardDeal(engine.TrumpHearts)
	// 13 unseen hearts: no heart in two cards is C(37,2)/C(50,2) = 666/1225.
	if got, want := hearts.holdsTrump(1), 559.0/1225; !near(got, want) {
		t.Fatalf("holdsTrump = %v, want %v", got, want)
	}
}

func TestNoCardsHeldCannotBeat(t *testing.T) {
	t.Parallel()
	best := engine.Card{Rank: engine.Two, Suit: engine.Clubs}
	for _, trump := range []engine.Trump{engine.TrumpClubs, engine.TrumpHearts, engine.NoTrumps} {
		tb := table{toolkit.AtDeal(0, 0, 0, trump)}
		for seat := engine.Seat(1); seat < engine.Seats; seat++ {
			if got := tb.canBeat(seat, best, engine.Clubs); got != 0 {
				t.Errorf("trump %v: canBeat for a seat with no cards = %v, want 0", trump, got)
			}
		}
	}
}

func inUnit(x float64) bool {
	return x >= -tolerance && x <= 1+tolerance
}

// TestChancesInPlayMatchTheGame plays whole games and checks the chances
// each seat gives at every point of play against what it knows for certain.
func TestChancesInPlayMatchTheGame(t *testing.T) {
	t.Parallel()
	for _, seed := range []engine.Seed{{11}, {12}} {
		for _, state := range gameStates(t, seed) {
			if p, ok := state.(engine.Playing); ok {
				checkChances(t, p)
			}
		}
	}
}

func checkChances(t *testing.T, p engine.Playing) {
	t.Helper()
	for me := engine.Seat(0); me < engine.Seats; me++ {
		view, ok := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
		if !ok {
			t.Fatal("view is not a PlayingView")
		}
		tb := table{toolkit.InPlay(view, me)}

		trumpSuit, hasTrump := p.Trump.Suit()
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if seat == me {
				continue
			}
			for suit := engine.Clubs; suit <= engine.Spades; suit++ {
				chance := tb.voidChance(seat, suit)
				if !inUnit(chance) {
					t.Fatalf("voidChance(%d, %v) = %v", seat, suit, chance)
				}
				if tb.IsVoid(seat, suit) && chance != 1 {
					t.Fatalf("voidChance of a known void = %v, want 1", chance)
				}
			}
			if chance := tb.holdsTrump(seat); !inUnit(chance) ||
				(hasTrump && tb.IsVoid(seat, trumpSuit) && chance != 0) ||
				(!hasTrump && chance != 0) {
				t.Fatalf("holdsTrump(%d) = %v with trump %v", seat, chance, p.Trump)
			}
			for _, c := range p.Hands[me] {
				above := tb.holdsAbove(seat, c)
				if !inUnit(above) || (tb.IsVoid(seat, c.Suit) && above != 0) {
					t.Fatalf("holdsAbove(%d, %v) = %v", seat, c, above)
				}
				beat := tb.canBeat(seat, c, c.Suit)
				if !inUnit(beat) || (tb.Held[seat] == 0 && beat != 0) {
					t.Fatalf("canBeat(%d, %v) = %v with %d cards held", seat, c, beat, tb.Held[seat])
				}
			}
		}
	}
}

// someTable draws a table at the deal, with some seats marked void in some
// suits, as a seat sees it after cards have been played.
func someTable(t *rapid.T) table {
	size := rapid.IntRange(1, 13).Draw(t, "size")
	hand := rapid.SliceOfNDistinct(rapid.SampledFrom(everyCard()), size, size,
		func(c engine.Card) engine.Card { return c }).Draw(t, "hand")
	trump := engine.Trump(rapid.IntRange(int(engine.TrumpClubs), int(engine.NoTrumps)).Draw(t, "trump"))
	me := engine.Seat(rapid.IntRange(0, 3).Draw(t, "seat"))
	tb := table{toolkit.AtDeal(me, toolkit.Of(hand...), size, trump)}
	for seat := range engine.Seats {
		for suit := range toolkit.Suits {
			tb.Void[seat][suit] = rapid.IntRange(0, 3).Draw(t, "void") == 0
		}
	}
	return tb
}

// tablesInPlay returns what each seat knows at every point of play of a game.
func tablesInPlay(t *testing.T) []table {
	t.Helper()
	var tables []table
	for _, state := range gameStates(t, engine.Seed{21}) {
		p, ok := state.(engine.Playing)
		if !ok {
			continue
		}
		for me := engine.Seat(0); me < engine.Seats; me++ {
			view := engine.ViewFor(p, engine.SeatViewer(me)).(engine.PlayingView)
			tables = append(tables, table{toolkit.InPlay(view, me)})
		}
	}
	return tables
}

// checkUnruffed checks the properties every table's unruffed has.
func checkUnruffed(tb table, fatalf func(string, ...any)) {
	trumpSuit, hasTrump := tb.Trump.Suit()
	allVoidInTrump := true
	for seat := engine.Seat(0); seat < engine.Seats; seat++ {
		if seat != tb.Me && hasTrump && !tb.IsVoid(seat, trumpSuit) {
			allVoidInTrump = false
		}
	}
	for suit := engine.Clubs; suit <= engine.Spades; suit++ {
		first := 1.0
		for seat := engine.Seat(0); seat < engine.Seats; seat++ {
			if seat != tb.Me {
				first *= 1 - tb.voidChance(seat, suit)*tb.holdsTrump(seat)
			}
		}
		if got := tb.unruffed(suit, 1); !near(got, first) {
			fatalf("unruffed(%v, 1) = %v, want %v", suit, got, first)
		}
		previous := math.Inf(1)
		for round := 1; round <= 14; round++ {
			got := tb.unruffed(suit, round)
			if math.IsNaN(got) || got < 0 || got > 1 {
				fatalf("unruffed(%v, %d) = %v", suit, round, got)
			}
			if got > previous+tolerance {
				fatalf("unruffed(%v, %d) = %v, above %v for the round before", suit, round, got, previous)
			}
			if (!hasTrump || allVoidInTrump) && got != 1 {
				fatalf("unruffed(%v, %d) = %v with trump %v, want 1", suit, round, got, tb.Trump)
			}
			previous = got
		}
	}
}

func TestUnruffedAtTheDeal(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		checkUnruffed(someTable(t), t.Fatalf)
	})
}

func TestUnruffedInPlay(t *testing.T) {
	t.Parallel()
	for _, tb := range tablesInPlay(t) {
		checkUnruffed(tb, t.Fatalf)
	}
}

// A seat known to be void in the suit trumps it whenever it holds a trump.
// The other two seats are void in trumps, so the one seat's chance is all
// that is left.
func TestUnruffedForAKnownVoid(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		tb := someTable(t)
		trumpSuit, hasTrump := tb.Trump.Suit()
		if !hasTrump {
			trumpSuit = engine.Spades
			tb.Trump = engine.TrumpSpades
		}
		suit := engine.Suit(rapid.IntRange(int(engine.Clubs), int(engine.Spades)).Draw(t, "suit"))
		if suit == trumpSuit {
			return
		}
		seat := tb.Me.Next()
		tb.Void = [engine.Seats][toolkit.Suits]bool{}
		tb.Void[seat][suit-engine.Clubs] = true
		for other := seat.Next(); other != tb.Me; other = other.Next() {
			tb.Void[other][trumpSuit-engine.Clubs] = true
		}
		want := 1 - tb.holdsTrump(seat)
		for round := 1; round <= 14; round++ {
			if got := tb.unruffed(suit, round); !near(got, want) {
				t.Fatalf("unruffed(%v, %d) = %v, want %v", suit, round, got, want)
			}
		}
	})
}

func TestUnruffedWorkedExample(t *testing.T) {
	t.Parallel()
	var hand []engine.Card
	for rank := engine.Two; rank < engine.Two+5; rank++ {
		hand = append(hand, engine.Card{Rank: rank, Suit: engine.Hearts})
	}
	for rank := engine.Two; rank < engine.Two+8; rank++ {
		hand = append(hand, engine.Card{Rank: rank, Suit: engine.Clubs})
	}
	tb := table{toolkit.AtDeal(0, toolkit.Of(hand...), 13, engine.TrumpSpades)}
	h := 1 - holds(0, 39, 13, 13)
	v := holds(0, 39, 8, 13)
	w := holdsAtMost(1, 39, 8, 13)
	cube := func(x float64) float64 { return x * x * x }
	if got, want := tb.unruffed(engine.Hearts, 1), cube(1-v*h); !near(got, want) {
		t.Errorf("unruffed(hearts, 1) = %v, want %v", got, want)
	}
	if got, want := tb.unruffed(engine.Hearts, 2), cube(1-w*h); !near(got, want) {
		t.Errorf("unruffed(hearts, 2) = %v, want %v", got, want)
	}
}
