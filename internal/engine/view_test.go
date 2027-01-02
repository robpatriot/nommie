package engine

import (
	"reflect"
	"testing"
)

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
