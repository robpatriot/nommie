package engine

import (
	"reflect"
	"slices"
	"testing"
)

// What each seat and a spectator see at one moment of the three-card round:
// hearts are trump, seat 0 has led the king of hearts, and seat 1 is to play.
func TestViewsOfATrickInProgress(t *testing.T) {
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	state, _ := mustApply(t, selection, 1, ChooseTrump{Trump: TrumpHearts})
	state, _ = mustApply(t, state, 0, PlayCard{card(t, "KH")})

	public := func(viewer Viewer) PlayingView {
		return PlayingView{
			GameView: GameView{Viewer: viewer},
			RoundView: RoundView{
				Number:    11,
				Dealer:    3,
				HandSize:  3,
				ToAct:     1,
				CardsHeld: [Seats]int{2, 3, 3, 3},
			},
			Bids:   [Seats]int{1, 2, 2, 1},
			Trump:  TrumpHearts,
			Leader: 0,
			Plays:  cards(t, "KH"),
		}
	}

	// Seat 1 is to act: it sees its hand and that it must follow hearts.
	want := public(SeatViewer(1))
	want.Hand = cards(t, "TS 3H 4C")
	want.Playable = cards(t, "3H")
	if got := ViewFor(state, SeatViewer(1)); !reflect.DeepEqual(got, want) {
		t.Errorf("seat 1 sees\n %+v\nwant\n %+v", got, want)
	}

	// Seat 0 has played: it sees its two remaining cards and nothing to play.
	want = public(SeatViewer(0))
	want.Hand = cards(t, "AS 2C")
	if got := ViewFor(state, SeatViewer(0)); !reflect.DeepEqual(got, want) {
		t.Errorf("seat 0 sees\n %+v\nwant\n %+v", got, want)
	}

	// A spectator sees the table and no hand.
	if got, want := ViewFor(state, Spectator()), public(Spectator()); !reflect.DeepEqual(got, want) {
		t.Errorf("a spectator sees\n %+v\nwant\n %+v", got, want)
	}
}

func TestViewsOfBiddingAndTrumpSelection(t *testing.T) {
	bidding := bidAll(t, threeCardRound(t), 1, 0, 1)

	// The dealer, seat 3, is to bid and sees why 1 is refused.
	dealer := ViewFor(bidding, SeatViewer(3)).(BiddingView)
	wantOptions := []BidOption{{Tricks: 0}, {Tricks: 1, Reason: BidDealerSum}, {Tricks: 2}, {Tricks: 3}}
	if !slices.Equal(dealer.Options, wantOptions) {
		t.Errorf("dealer's options = %+v, want %+v", dealer.Options, wantOptions)
	}
	// Seat 0, left of the dealer, bid first.
	wantBids := []SeatBid{{Seat: 0, Tricks: 1}, {Seat: 1, Tricks: 0}, {Seat: 2, Tricks: 1}}
	if !slices.Equal(dealer.Bids, wantBids) || dealer.ToAct != 3 {
		t.Errorf("dealer sees bids %v and seat %d to act", dealer.Bids, dealer.ToAct)
	}
	if !slices.Equal(dealer.Hand, cards(t, "9S 7H 8C")) {
		t.Errorf("dealer's hand = %v", dealer.Hand)
	}
	// Another seat sees the same bids but no options.
	other := ViewFor(bidding, SeatViewer(0)).(BiddingView)
	if other.Options != nil || !slices.Equal(other.Bids, wantBids) {
		t.Errorf("seat 0 sees options %v and bids %v", other.Options, other.Bids)
	}

	// Seat 1 wins the bidding and alone sees the trump choices.
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	chooser := ViewFor(selection, SeatViewer(1)).(TrumpSelectionView)
	if !slices.Equal(chooser.Choices, trumps[:]) || chooser.ToAct != 1 {
		t.Errorf("chooser sees choices %v and seat %d to act", chooser.Choices, chooser.ToAct)
	}
	if chooser.Bids != [Seats]int{1, 2, 2, 1} || chooser.Number != 11 || chooser.Dealer != 3 || chooser.HandSize != 3 {
		t.Errorf("chooser sees bids %v in round %d, dealer %d, hand size %d",
			chooser.Bids, chooser.Number, chooser.Dealer, chooser.HandSize)
	}
	for _, viewer := range []Viewer{SeatViewer(0), SeatViewer(2), SeatViewer(3), Spectator()} {
		if v := ViewFor(selection, viewer).(TrumpSelectionView); v.Choices != nil {
			t.Errorf("%+v sees trump choices %v", viewer, v.Choices)
		}
	}
}

func TestViewOfCompletedTricksAndFinishedGame(t *testing.T) {
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	state, _ := mustApply(t, selection, 1, ChooseTrump{Trump: TrumpHearts})
	for _, text := range []string{"AS", "TS", "QS", "9S"} {
		seat, _ := ToAct(state)
		state, _ = mustApply(t, state, seat, PlayCard{card(t, text)})
	}
	v := ViewFor(state, Spectator()).(PlayingView)
	wantTrick := Trick{Leader: 0, Cards: [Seats]Card(cards(t, "AS TS QS 9S")), Winner: 0}
	if !slices.Equal(v.Tricks, []Trick{wantTrick}) || v.TricksWon != [Seats]int{1, 0, 0, 0} {
		t.Errorf("tricks = %+v, won = %v", v.Tricks, v.TricksWon)
	}
	if v.Leader != 0 || len(v.Plays) != 0 || v.CardsHeld != [Seats]int{2, 2, 2, 2} {
		t.Errorf("after one trick: leader %d, plays %v, cards held %v", v.Leader, v.Plays, v.CardsHeld)
	}

	finished := Finished{Game: Game{Seed: pinnedSeed(), Completed: []RoundResult{
		{Scores: [Seats]int{11, 0, 3, 0}},
		{Scores: [Seats]int{1, 12, 0, 0}},
	}}}
	want := FinishedView{
		GameView: GameView{
			Viewer: SeatViewer(2),
			Totals: [Seats]int{12, 12, 3, 0},
		},
		Winners: []Seat{0, 1},
	}
	got := ViewFor(finished, SeatViewer(2)).(FinishedView)
	if results := resultsOf(got.Completed); !reflect.DeepEqual(results, finished.Completed) {
		t.Errorf("finished view's completed rounds = %+v, want %+v", results, finished.Completed)
	}
	got.Completed = nil
	if !reflect.DeepEqual(got, want) {
		t.Errorf("finished view = %+v, want %+v", got, want)
	}
}

// resultsOf returns the result each completed round of a view embeds.
func resultsOf(rounds []CompletedRound) []RoundResult {
	if rounds == nil {
		return nil
	}
	results := make([]RoundResult, len(rounds))
	for i, round := range rounds {
		results[i] = round.RoundResult
	}
	return results
}

func TestViewerSeats(t *testing.T) {
	if seat, ok := SeatViewer(2).Seat(); !ok || seat != 2 {
		t.Errorf("SeatViewer(2).Seat() = %d, %v", seat, ok)
	}
	// A seat number that is not a seat must never be given a hand.
	for _, viewer := range []Viewer{Spectator(), {}, SeatViewer(4), SeatViewer(255)} {
		if _, ok := viewer.Seat(); ok {
			t.Errorf("%+v has a seat", viewer)
		}
		if v := ViewFor(threeCardRound(t), viewer).(BiddingView); len(v.Hand) != 0 || v.Options != nil {
			t.Errorf("%+v sees hand %v and options %v", viewer, v.Hand, v.Options)
		}
	}
	if got := ViewFor(nil, SeatViewer(0)); got != nil {
		t.Errorf("ViewFor(nil) = %v", got)
	}
}

// Changing what a view holds must not reach the state it was made from.
func TestViewSharesNothingWithTheState(t *testing.T) {
	selection := bidAll(t, threeCardRound(t), 1, 2, 2, 1)
	state, _ := mustApply(t, selection, 1, ChooseTrump{Trump: TrumpHearts})
	for _, text := range []string{"AS", "TS", "QS", "9S", "KH"} {
		seat, _ := ToAct(state)
		state, _ = mustApply(t, state, seat, PlayCard{card(t, text)})
	}
	playing := state.(Playing)
	playing.Completed = []RoundResult{{Scores: [Seats]int{1, 2, 3, 4}}}
	before := deepCopy(playing)

	v := ViewFor(playing, SeatViewer(1)).(PlayingView)
	v.Hand[0] = Card{}
	v.Playable[0] = Card{}
	v.Plays[0] = Card{}
	v.Tricks[0] = Trick{}
	v.Completed[0] = CompletedRound{}

	if !reflect.DeepEqual(State(playing), before) {
		t.Error("changing a view changed the state")
	}

	bidding := bidAll(t, threeCardRound(t), 1, 0, 1).(Bidding)
	beforeBidding := deepCopy(bidding)
	b := ViewFor(bidding, SeatViewer(3)).(BiddingView)
	b.Bids[0] = SeatBid{}
	b.Options[0] = BidOption{}
	b.Hand[0] = Card{}
	if !reflect.DeepEqual(State(bidding), beforeBidding) {
		t.Error("changing a bidding view changed the state")
	}

	choices := ViewFor(selection, SeatViewer(1)).(TrumpSelectionView).Choices
	choices[0] = 0
	if trumps[0] != TrumpClubs {
		t.Error("changing a view's trump choices changed the engine's table")
	}
}
