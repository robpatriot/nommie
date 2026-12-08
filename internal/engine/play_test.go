package engine

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The numbers in docs/game-rules.md, stated once against the constants the
// rest of the tests use.
func TestConstantsMatchTheRules(t *testing.T) {
	if Seats != 4 || Rounds != 26 || DeckSize != 52 || ExactBidBonus != 10 || zeroBidLimit != 3 {
		t.Errorf("Seats %d, Rounds %d, DeckSize %d, ExactBidBonus %d, zeroBidLimit %d; want 4, 26, 52, 10, 3",
			Seats, Rounds, DeckSize, ExactBidBonus, zeroBidLimit)
	}
}

// aiTable is a table of four AI players, for a game with no pregame.
func aiTable() [Seats]Occupant {
	return [Seats]Occupant{AI{}, AI{}, AI{}, AI{}}
}

// cards reads a space-separated list such as "AS KH 2C".
func cards(t *testing.T, text string) []Card {
	t.Helper()
	var out []Card
	for _, word := range strings.Fields(text) {
		c, err := ParseCard(word)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func card(t *testing.T, text string) Card {
	t.Helper()
	return cards(t, text)[0]
}

func mustApply(t *testing.T, state State, seat Seat, action Action) (State, []Event) {
	t.Helper()
	next, events, err := Apply(state, seat, action)
	if err != nil {
		t.Fatalf("Apply(seat %d, %#v): %v", seat, action, err)
	}
	return next, events
}

// refused applies a move that must be refused and returns the rule error.
func refused[E RuleError](t *testing.T, state State, seat Seat, action Action) E {
	t.Helper()
	next, events, err := Apply(state, seat, action)
	var want E
	if !errors.As(err, &want) {
		t.Fatalf("Apply(seat %d, %#v) error = %v, want %T", seat, action, err, want)
	}
	if next != nil || events != nil {
		t.Fatalf("a refused move returned state %v and events %v", next, events)
	}
	return want
}

// mustRefuse is refused for a caller with no use for the error's details.
func mustRefuse[E RuleError](t *testing.T, state State, seat Seat, action Action) {
	t.Helper()
	_ = refused[E](t, state, seat, action)
}

// threeCardRound is round 11 (three cards each) with seat 3 dealing.
func threeCardRound(t *testing.T) Bidding {
	t.Helper()
	return Bidding{
		Round: Round{
			Number: 11,
			Dealer: 3,
			Hands: Hands{
				cards(t, "AS KH 2C"),
				cards(t, "TS 3H 4C"),
				cards(t, "QS 5D 6C"),
				cards(t, "9S 7H 8C"),
			},
		},
	}
}

func bidAll(t *testing.T, state State, bids ...int) State {
	t.Helper()
	for _, n := range bids {
		seat, _ := ToAct(state)
		state, _ = mustApply(t, state, seat, Bid{Tricks: n})
	}
	return state
}

// A whole round by hand. It shows: the seat left of the dealer bids first and
// leads the first trick whoever won the bidding; the earlier of two equal
// highest bids chooses trump; a discard does not win; the trick winner leads
// next; scoring; and the dealer and first bidder moving on for the next round.
func TestARoundPlayedByHand(t *testing.T) {
	var state State = threeCardRound(t)

	// Seat 0 bids first, the dealer (seat 3) last. 1+2+2+1 is not 3.
	state = bidAll(t, state, 1, 2, 2, 1)
	selection, ok := state.(TrumpSelection)
	if !ok {
		t.Fatalf("after four bids the state is %T", state)
	}
	if got := selection.WinningBidder(); got != 1 {
		t.Fatalf("winning bidder = %d, want 1: seats 1 and 2 both bid 2 and seat 1 bid first", got)
	}
	state, _ = mustApply(t, state, 1, ChooseTrump{Trump: TrumpHearts})

	if seat, _ := ToAct(state); seat != 0 {
		t.Fatalf("seat %d leads the first trick, want 0, the seat left of the dealer", seat)
	}
	plays := []struct {
		seat Seat
		card string
	}{
		// Spades led, no trump played: the ace wins for seat 0.
		{0, "AS"}, {1, "TS"}, {2, "QS"}, {3, "9S"},
		// Seat 0 leads again. Seat 2 has no heart and discards.
		{0, "KH"}, {1, "3H"}, {2, "5D"}, {3, "7H"},
		// Clubs: the eight wins for seat 3.
		{0, "2C"}, {1, "4C"}, {2, "6C"}, {3, "8C"},
	}
	var events []Event
	for _, p := range plays {
		if seat, _ := ToAct(state); seat != p.seat {
			t.Fatalf("seat %d is to play %s, want seat %d", seat, p.card, p.seat)
		}
		state, events = mustApply(t, state, p.seat, PlayCard{Card: card(t, p.card)})
	}

	want := RoundResult{
		Dealer: 3,
		Bids:   [Seats]int{1, 2, 2, 1},
		Trump:  TrumpHearts,
		Tricks: [Seats]int{2, 0, 0, 1},
		// Seat 0 won 2 against a bid of 1: 2 points. Seat 3 won 1 as bid: 11.
		Scores: [Seats]int{2, 0, 0, 11},
	}
	wantEvents := []Event{
		CardPlayed{Seat: 3, Card: card(t, "8C")},
		TrickWon{Trick: Trick{
			Leader: 0,
			Cards:  [Seats]Card(cards(t, "2C 4C 6C 8C")),
			Winner: 3,
		}},
		RoundScored{Number: 11, Result: want},
		RoundStarted{Number: 12, Dealer: 0},
	}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Errorf("events of the last card:\n got %#v\nwant %#v", events, wantEvents)
	}

	next, ok := state.(Bidding)
	if !ok {
		t.Fatalf("after the last trick the state is %T", state)
	}
	if len(next.Completed) != 1 || next.Completed[0] != want {
		t.Errorf("completed rounds = %+v, want one: %+v", next.Completed, want)
	}
	if next.Totals() != want.Scores {
		t.Errorf("totals = %v, want %v", next.Totals(), want.Scores)
	}
	if next.Number != 12 || next.Dealer != 0 || next.HandSize() != 2 {
		t.Errorf("next round is %d with dealer %d and %d cards, want 12, 0 and 2",
			next.Number, next.Dealer, next.HandSize())
	}
	for seat, hand := range next.Hands {
		if len(hand) != 2 {
			t.Errorf("seat %d holds %d cards in the next round", seat, len(hand))
		}
	}

	// The dealer has moved on, so the first bidder and the first leader of
	// the next round are seat 1.
	if seat, _ := ToAct(state); seat != 1 {
		t.Errorf("seat %d bids first in the next round, want 1", seat)
	}
	state = bidAll(t, state, 0, 0, 0, 1)
	seat, _ := ToAct(state)
	state, _ = mustApply(t, state, seat, ChooseTrump{Trump: NoTrumps})
	if seat, _ := ToAct(state); seat != 1 {
		t.Errorf("seat %d leads the next round's first trick, want 1", seat)
	}
}

func TestBidMustBeInRange(t *testing.T) {
	state := threeCardRound(t)
	for _, n := range []int{-1, 4, 13} {
		err := refused[BidNotAllowedError](t, state, 0, Bid{Tricks: n})
		if want := (BidNotAllowedError{Reason: BidOutOfRange, Bid: n, Min: 0, Max: 3}); err != want {
			t.Errorf("bid %d: error %+v, want %+v", n, err, want)
		}
	}
	for n := 0; n <= 3; n++ {
		mustApply(t, state, 0, Bid{Tricks: n})
	}
}

func TestDealerMayNotMakeBidsAddUpToHandSize(t *testing.T) {
	// Three cards each; the first three seats bid 1, 0, 1.
	state := bidAll(t, threeCardRound(t), 1, 0, 1)

	err := refused[BidNotAllowedError](t, state, 3, Bid{Tricks: 1})
	if err.Reason != BidDealerSum {
		t.Errorf("reason = %d, want BidDealerSum", err.Reason)
	}
	for _, n := range []int{0, 2, 3} {
		mustApply(t, state, 3, Bid{Tricks: n})
	}

	// The rule binds only the dealer: earlier seats may reach the hand size.
	early := bidAll(t, threeCardRound(t), 1, 2)
	mustApply(t, early, 2, Bid{Tricks: 0})
}

// zeroHistory returns a game in which the seats bid as given in each
// completed round, one row per round.
func zeroHistory(rounds ...[Seats]int) Game {
	var g Game
	for _, bids := range rounds {
		g.Completed = append(g.Completed, RoundResult{Bids: bids})
	}
	return g
}

func TestZeroBidLimit(t *testing.T) {
	tests := []struct {
		name    string
		seat0   []int // seat 0's bid in each completed round
		allowed bool
	}{
		{"no history", nil, true},
		{"one zero", []int{0}, true},
		{"two zeros: a third is allowed", []int{0, 0}, true},
		{"three zeros: a fourth is refused", []int{0, 0, 0}, false},
		{"four zeros cannot happen but would still refuse", []int{0, 0, 0, 0}, false},
		{"a bid above zero in the last three", []int{0, 0, 1}, true},
		{"only the last three count", []int{0, 0, 0, 0, 1}, true},
		{"the run restarts after a bid above zero", []int{0, 0, 0, 2, 0, 0}, true},
		{"late in the game", []int{1, 1, 1, 1, 0, 0, 0}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rounds [][Seats]int
			for _, bid := range tt.seat0 {
				// The other seats always bid 1, so only seat 0 can be limited.
				rounds = append(rounds, [Seats]int{bid, 1, 1, 1})
			}
			state := threeCardRound(t)
			state.Game = zeroHistory(rounds...)

			if tt.allowed {
				mustApply(t, state, 0, Bid{Tricks: 0})
				return
			}
			err := refused[BidNotAllowedError](t, state, 0, Bid{Tricks: 0})
			if err.Reason != BidZeroLimit {
				t.Errorf("reason = %d, want BidZeroLimit", err.Reason)
			}
			mustApply(t, state, 0, Bid{Tricks: 1})
		})
	}
}

func TestZeroBidLimitIsPerSeat(t *testing.T) {
	state := threeCardRound(t)
	state.Game = zeroHistory(
		[Seats]int{0, 1, 2, 0},
		[Seats]int{0, 0, 2, 0},
		[Seats]int{0, 2, 2, 1},
	)
	mustRefuse[BidNotAllowedError](t, state, 0, Bid{Tricks: 0})
	var next State
	next, _ = mustApply(t, state, 0, Bid{Tricks: 1})
	next, _ = mustApply(t, next, 1, Bid{Tricks: 0})
	mustApply(t, next, 2, Bid{Tricks: 0})
}

// A dealer forced off two bids at once: 0 by the zero-bid limit and 2 by the
// dealer rule. The options name each reason.
func TestBidOptionsGiveTheReasons(t *testing.T) {
	state := threeCardRound(t)
	state.Game = zeroHistory(
		[Seats]int{1, 1, 1, 0},
		[Seats]int{1, 1, 1, 0},
		[Seats]int{1, 1, 1, 0},
	)
	dealer := bidAll(t, state, 1, 0, 0).(Bidding)

	want := []BidOption{
		{Tricks: 0, Reason: BidZeroLimit},
		{Tricks: 1},
		{Tricks: 2, Reason: BidDealerSum},
		{Tricks: 3},
	}
	if got := dealer.BidOptions(); !slices.Equal(got, want) {
		t.Errorf("BidOptions = %+v, want %+v", got, want)
	}
	if got, want := LegalActions(dealer), []Action{Bid{Tricks: 1}, Bid{Tricks: 3}}; !slices.Equal(got, want) {
		t.Errorf("LegalActions = %+v, want %+v", got, want)
	}
}

// Whatever the earlier bids and history, the rules leave the dealer a bid:
// at most two of at least three values are refused.
func TestDealerAlwaysHasALegalBid(t *testing.T) {
	locked := zeroHistory([Seats]int{}, [Seats]int{}, [Seats]int{})
	for number := 1; number <= Rounds; number++ {
		size := handSizes[number-1]
		for a := 0; a <= size; a++ {
			for b := 0; b <= size; b++ {
				for c := 0; c <= size; c++ {
					state := Bidding{
						Game:  locked,
						Round: Round{Number: number, Dealer: 3},
						Bids:  []int{a, b, c},
					}
					if len(LegalActions(state)) == 0 {
						t.Fatalf("round %d after bids %d, %d, %d: the dealer has no legal bid", number, a, b, c)
					}
				}
			}
		}
	}
}

func TestMovesAreRefusedOutOfTurnAndOutOfPhase(t *testing.T) {
	bidding := threeCardRound(t)
	selection := bidAll(t, bidding, 1, 2, 2, 1)
	playing, _ := mustApply(t, selection, 1, ChooseTrump{Trump: TrumpHearts})
	finished := Finished{}

	if err := refused[OutOfTurnError](t, bidding, 1, Bid{Tricks: 1}); err.ToAct != 0 {
		t.Errorf("bidding: ToAct = %d, want 0", err.ToAct)
	}
	// The winning bidder is seat 1; nobody else may choose trump.
	if err := refused[OutOfTurnError](t, selection, 0, ChooseTrump{Trump: NoTrumps}); err.ToAct != 1 {
		t.Errorf("trump selection: ToAct = %d, want 1", err.ToAct)
	}
	if err := refused[OutOfTurnError](t, playing, 3, PlayCard{Card: card(t, "9S")}); err.ToAct != 0 {
		t.Errorf("playing: ToAct = %d, want 0", err.ToAct)
	}
	mustRefuse[OutOfTurnError](t, bidding, Seat(7), Bid{Tricks: 1})

	tests := []struct {
		state    State
		action   Action
		expected Phase
	}{
		{bidding, PlayCard{Card: card(t, "AS")}, PhasePlaying},
		{bidding, ChooseTrump{Trump: NoTrumps}, PhaseTrumpSelection},
		{selection, Bid{Tricks: 1}, PhaseBidding},
		{selection, PlayCard{Card: card(t, "AS")}, PhasePlaying},
		{playing, Bid{Tricks: 1}, PhaseBidding},
		{playing, ChooseTrump{Trump: NoTrumps}, PhaseTrumpSelection},
		{finished, Bid{Tricks: 1}, PhaseBidding},
		{finished, ChooseTrump{Trump: NoTrumps}, PhaseTrumpSelection},
		{finished, PlayCard{Card: card(t, "AS")}, PhasePlaying},
	}
	for _, tt := range tests {
		seat, _ := ToAct(tt.state)
		err := refused[PhaseMismatchError](t, tt.state, seat, tt.action)
		if want := (PhaseMismatchError{Expected: tt.expected, Actual: tt.state.Phase()}); err != want {
			t.Errorf("%T in %T: error %+v, want %+v", tt.action, tt.state, err, want)
		}
	}

	if _, ok := ToAct(finished); ok {
		t.Error("a seat is to act in a finished game")
	}
	if got := LegalActions(finished); len(got) != 0 {
		t.Errorf("LegalActions of a finished game = %v", got)
	}
}

// A call that is malformed is a fault in the caller. It must not come back as
// a RuleError, which would be reported to a player as a refused move.
func TestMalformedCallsAreFaultsNotRefusedMoves(t *testing.T) {
	bidding := threeCardRound(t)
	tests := []struct {
		name   string
		state  State
		action Action
	}{
		{"nil action", bidding, nil},
		{"nil state", nil, Bid{Tricks: 1}},
		{"pointer to an action", bidding, &Bid{Tricks: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next, events, err := Apply(tt.state, 0, tt.action)
			if err == nil || next != nil || events != nil {
				t.Fatalf("Apply = %v, %v, %v; want only an error", next, events, err)
			}
			if _, isRule := errors.AsType[RuleError](err); isRule {
				t.Errorf("error %v is a RuleError", err)
			}
		})
	}
	if _, ok := ToAct(nil); ok {
		t.Error("a seat is to act in a nil state")
	}
	if got := LegalActions(nil); len(got) != 0 {
		t.Errorf("LegalActions(nil) = %v", got)
	}
}

// A state whose round number is not a round of the game has a hand size of 0:
// it offers only the bid of 0 and does not panic.
func TestRoundNumberOutOfRange(t *testing.T) {
	for _, number := range []int{-1, 0, Rounds + 1} {
		state := Bidding{Round: Round{Number: number}}
		if got := state.HandSize(); got != 0 {
			t.Errorf("round %d: HandSize = %d, want 0", number, got)
		}
		if got, want := LegalActions(state), []Action{Bid{Tricks: 0}}; !slices.Equal(got, want) {
			t.Errorf("round %d: LegalActions = %v, want %v", number, got, want)
		}
		mustRefuse[BidNotAllowedError](t, state, 1, Bid{Tricks: 1})
	}
}

func TestTrumpChoiceMustBeValid(t *testing.T) {
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	for _, trump := range []Trump{0, 6, 255} {
		mustRefuse[InvalidTrumpError](t, selection, 1, ChooseTrump{Trump: trump})
	}
	want := []Action{
		ChooseTrump{TrumpClubs}, ChooseTrump{TrumpDiamonds}, ChooseTrump{TrumpHearts},
		ChooseTrump{TrumpSpades}, ChooseTrump{NoTrumps},
	}
	if got := LegalActions(selection); !slices.Equal(got, want) {
		t.Errorf("LegalActions = %v, want %v", got, want)
	}
	for _, action := range want {
		next, _ := mustApply(t, selection, 1, action)
		if got := next.(Playing).Trump; got != action.(ChooseTrump).Trump {
			t.Errorf("trump = %d after choosing %d", got, action.(ChooseTrump).Trump)
		}
	}
}

func TestFollowingSuit(t *testing.T) {
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	playing, _ := mustApply(t, selection, 1, ChooseTrump{Trump: TrumpSpades})

	// The leader may play anything it holds.
	if got, want := LegalActions(playing), []Action{
		PlayCard{card(t, "AS")}, PlayCard{card(t, "KH")}, PlayCard{card(t, "2C")},
	}; !slices.Equal(got, want) {
		t.Errorf("leader's LegalActions = %v, want %v", got, want)
	}
	if err := refused[CardNotInHandError](t, playing, 0, PlayCard{card(t, "TS")}); err.Card != card(t, "TS") {
		t.Errorf("CardNotInHandError.Card = %v", err.Card)
	}
	mustRefuse[InvalidCardError](t, playing, 0, PlayCard{})
	mustRefuse[InvalidCardError](t, playing, 0, PlayCard{Card{Rank: 15, Suit: Spades}})

	// Hearts led. Seat 1 holds a heart and must play it.
	afterLead, _ := mustApply(t, playing, 0, PlayCard{card(t, "KH")})
	if err := refused[MustFollowSuitError](t, afterLead, 1, PlayCard{card(t, "TS")}); err.Suit != Hearts {
		t.Errorf("MustFollowSuitError.Suit = %d, want hearts", err.Suit)
	}
	if got, want := LegalActions(afterLead), []Action{PlayCard{card(t, "3H")}}; !slices.Equal(got, want) {
		t.Errorf("LegalActions when holding the suit led = %v, want %v", got, want)
	}
	// A card already played is no longer held.
	afterFollow, _ := mustApply(t, afterLead, 1, PlayCard{card(t, "3H")})
	mustRefuse[OutOfTurnError](t, afterFollow, 1, PlayCard{card(t, "3H")})

	// Seat 2 has no heart and may play anything, a trump included.
	if got, want := LegalActions(afterFollow), []Action{
		PlayCard{card(t, "QS")}, PlayCard{card(t, "5D")}, PlayCard{card(t, "6C")},
	}; !slices.Equal(got, want) {
		t.Errorf("LegalActions when void in the suit led = %v, want %v", got, want)
	}
	afterTrump, _ := mustApply(t, afterFollow, 2, PlayCard{card(t, "QS")})
	next, events := mustApply(t, afterTrump, 3, PlayCard{card(t, "7H")})
	won := events[1].(TrickWon)
	if won.Trick.Winner != 2 {
		t.Errorf("trick winner = %d, want 2, who trumped", won.Trick.Winner)
	}
	if seat, _ := ToAct(next); seat != 2 {
		t.Errorf("seat %d leads the next trick, want the winner, 2", seat)
	}
	if got := next.(Playing).Hands[0]; !slices.Equal(got, cards(t, "AS 2C")) {
		t.Errorf("seat 0 holds %v after playing KH", got)
	}
}

func TestTrickWinner(t *testing.T) {
	tests := []struct {
		name   string
		leader Seat
		cards  string // seats 0 to 3
		trump  Trump
		winner Seat
	}{
		{"highest of the suit led", 0, "9H KH 2H QH", TrumpSpades, 1},
		{"ace is high", 2, "KD AD QD 2D", NoTrumps, 1},
		{"ten beats nine", 0, "9C TC 2C 3C", NoTrumps, 1},
		{"a low trump beats the ace led", 0, "AH 2S KH QH", TrumpSpades, 1},
		{"highest of two trumps", 0, "AH 2S KH 9S", TrumpSpades, 3},
		{"trump led", 1, "3S 9S KS 2H", TrumpSpades, 2},
		{"a higher card of another suit does not win", 0, "2H AD AC AS", TrumpHearts, 0},
		{"no trumps: the trump-less ace of another suit loses", 0, "2H AS 3H AD", NoTrumps, 2},
		{"the suit led is the leader's, not seat 0's", 3, "AD KD 3C 2C", TrumpHearts, 2},
		{"discards with a trump suit that nobody played", 2, "AS AD 5C AH", TrumpDiamonds, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trick := Trick{Leader: tt.leader, Cards: [Seats]Card(cards(t, tt.cards))}
			if got := trickWinner(trick, tt.trump); got != tt.winner {
				t.Errorf("winner = %d, want %d", got, tt.winner)
			}
		})
	}
}

func TestScoring(t *testing.T) {
	p := Playing{
		Round: Round{Number: 8, Dealer: 2},
		Bids:  [Seats]int{0, 3, 2, 0},
		Trump: NoTrumps,
		// Seat 1 wins 3, seat 2 wins 3, seat 3 wins none.
		Tricks: []Trick{{Winner: 1}, {Winner: 2}, {Winner: 1}, {Winner: 2}, {Winner: 2}, {Winner: 1}},
	}
	got := p.score()
	want := RoundResult{
		Dealer: 2,
		Bids:   p.Bids,
		Trump:  NoTrumps,
		Tricks: [Seats]int{0, 3, 3, 0},
		// A bid of 0 kept earns the bonus alone. Missing a bid loses only
		// the bonus: seat 2 keeps its 3 trick points.
		Scores: [Seats]int{10, 13, 3, 10},
	}
	if got != want {
		t.Errorf("score = %+v, want %+v", got, want)
	}
}

func TestWinners(t *testing.T) {
	tests := []struct {
		name    string
		rounds  [][Seats]int // scores per round
		winners []Seat
	}{
		{"one winner", [][Seats]int{{1, 12, 3, 0}, {11, 2, 0, 0}}, []Seat{1}},
		{"joint winners", [][Seats]int{{11, 0, 3, 0}, {1, 12, 0, 0}}, []Seat{0, 1}},
		{"all four level", [][Seats]int{{5, 5, 5, 5}}, []Seat{0, 1, 2, 3}},
		{"all on nothing", [][Seats]int{{0, 0, 0, 0}}, []Seat{0, 1, 2, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var f Finished
			for _, scores := range tt.rounds {
				f.Completed = append(f.Completed, RoundResult{Scores: scores})
			}
			if got := f.Winners(); !slices.Equal(got, tt.winners) {
				t.Errorf("Winners = %v, want %v", got, tt.winners)
			}
		})
	}
}

// playOut plays the first legal action each time until the game ends,
// checking that Apply never changes the state it is given.
func playOut(t *testing.T, state State) (Finished, []Event) {
	t.Helper()
	var all []Event
	for {
		seat, ok := ToAct(state)
		if !ok {
			return state.(Finished), all
		}
		actions := LegalActions(state)
		if len(actions) == 0 {
			t.Fatalf("seat %d is to act in %T but has no legal action", seat, state)
		}
		before := deepCopy(state)
		next, events := mustApply(t, state, seat, actions[0])
		if !reflect.DeepEqual(state, before) {
			t.Fatalf("Apply changed the state it was given (%T, %#v)", state, actions[0])
		}
		state, all = next, append(all, events...)
	}
}

// deepCopy returns a copy of state that shares no slice with it.
func deepCopy(state State) State {
	copyGame := func(g Game) Game {
		g.Completed = slices.Clone(g.Completed)
		return g
	}
	copyRound := func(r Round) Round {
		for seat := range r.Hands {
			r.Hands[seat] = slices.Clone(r.Hands[seat])
		}
		return r
	}
	switch s := state.(type) {
	case Bidding:
		s.Game, s.Round, s.Bids = copyGame(s.Game), copyRound(s.Round), slices.Clone(s.Bids)
		return s
	case TrumpSelection:
		s.Game, s.Round = copyGame(s.Game), copyRound(s.Round)
		return s
	case Playing:
		s.Game, s.Round = copyGame(s.Game), copyRound(s.Round)
		s.Tricks, s.Plays = slices.Clone(s.Tricks), slices.Clone(s.Plays)
		return s
	case Finished:
		s.Game = copyGame(s.Game)
		return s
	case Pregame:
		// An unstarted game holds no slices: copying the value copies
		// everything.
		return s
	case Abandoned:
		s.Game = copyGame(s.Game)
		return s
	}
	return nil
}

func TestAGamePlaysThroughAllRounds(t *testing.T) {
	seed := pinnedSeed()
	start, _, err := StartWithoutPregame(seed, aiTable())
	if err != nil {
		t.Fatal(err)
	}
	if start.Number != 1 || start.Dealer != FirstDealer(seed) || len(start.Completed) != 0 {
		t.Fatalf("StartWithoutPregame gave round %d, dealer %d, %d completed rounds", start.Number, start.Dealer, len(start.Completed))
	}

	finished, events := playOut(t, start)

	if len(finished.Completed) != Rounds {
		t.Fatalf("game finished after %d rounds, want %d", len(finished.Completed), Rounds)
	}
	dealer := FirstDealer(seed)
	for i, r := range finished.Completed {
		if r.Dealer != dealer {
			t.Errorf("round %d was dealt by seat %d, want %d", i+1, r.Dealer, dealer)
		}
		dealer = dealer.Next()
		won := 0
		for _, n := range r.Tricks {
			won += n
		}
		if won != handSizes[i] {
			t.Errorf("round %d: %d tricks won, want %d", i+1, won, handSizes[i])
		}
	}
	last, ok := events[len(events)-1].(GameFinished)
	if !ok {
		t.Fatalf("last event is %T, want GameFinished", events[len(events)-1])
	}
	if last.Totals != finished.Totals() || !slices.Equal(last.Winners, finished.Winners()) {
		t.Errorf("GameFinished %+v disagrees with the state: totals %v, winners %v",
			last, finished.Totals(), finished.Winners())
	}
}
