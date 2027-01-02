package toolkit_test

import (
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/toolkit"
	"github.com/robpatriot/nommie/internal/engine"
)

func card(rank engine.Rank, suit engine.Suit) engine.Card {
	return engine.Card{Rank: rank, Suit: suit}
}

// A set counts its cards and lists them by suit, then from the lowest rank up.
func TestCardSets(t *testing.T) {
	c2, c7 := card(engine.Two, engine.Clubs), card(engine.Seven, engine.Clubs)
	dj, h10 := card(engine.Jack, engine.Diamonds), card(engine.Ten, engine.Hearts)
	sa := card(engine.Ace, engine.Spades)
	set := toolkit.Of(sa, c7, h10, c2, dj)
	if got, want := set.List(), []engine.Card{c2, c7, dj, h10, sa}; !slices.Equal(got, want) {
		t.Errorf("List() = %v, want %v", got, want)
	}
	if set.Count() != 5 || set.CountIn(engine.Clubs) != 2 || set.CountIn(engine.Spades) != 1 {
		t.Errorf("counts = %d, %d clubs, %d spades, want 5, 2, 1",
			set.Count(), set.CountIn(engine.Clubs), set.CountIn(engine.Spades))
	}

	var hearts []engine.Card
	for rank := engine.Two; rank <= engine.Ace; rank++ {
		hearts = append(hearts, card(rank, engine.Hearts))
	}
	// The whole suit; above the queen, its last two; above the two, all but
	// the two; above the ace, none.
	for i, c := range []struct {
		got  toolkit.Cards
		want []engine.Card
	}{
		{toolkit.SuitCards(engine.Hearts), hearts},
		{toolkit.HigherCards(card(engine.Queen, engine.Hearts)), hearts[11:]},
		{toolkit.HigherCards(card(engine.Two, engine.Hearts)), hearts[1:]},
		{toolkit.HigherCards(card(engine.Ace, engine.Hearts)), nil},
	} {
		if got := c.got.List(); !slices.Equal(got, c.want) {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}

func TestWinningAndTrumps(t *testing.T) {
	h5, hk := card(engine.Five, engine.Hearts), card(engine.King, engine.Hearts)
	s2, s9 := card(engine.Two, engine.Spades), card(engine.Nine, engine.Spades)
	ca := card(engine.Ace, engine.Clubs)
	for name, c := range map[string]struct {
		plays []engine.Card
		trump engine.Trump
		want  engine.Card
	}{
		"highest of the suit led":  {[]engine.Card{h5, hk, ca}, engine.TrumpSpades, hk},
		"a trump beats it":         {[]engine.Card{hk, s2, h5}, engine.TrumpSpades, s2},
		"a higher trump":           {[]engine.Card{hk, s2, s9}, engine.TrumpSpades, s9},
		"no trumps, off suit lost": {[]engine.Card{h5, s9, ca}, engine.NoTrumps, h5},
	} {
		if got := toolkit.Winning(c.plays, c.trump); got != c.want {
			t.Errorf("%s: Winning = %v, want %v", name, got, c.want)
		}
	}
	if !toolkit.IsTrump(s2, engine.TrumpSpades) || toolkit.IsTrump(hk, engine.TrumpSpades) {
		t.Error("under spades, the spades alone are trumps")
	}
	for _, c := range []engine.Card{h5, s2, ca, card(engine.Ace, engine.Diamonds)} {
		if toolkit.IsTrump(c, engine.NoTrumps) {
			t.Errorf("%v is a trump under no trumps", c)
		}
	}
}

// Before a card is played a seat has seen only its own hand.
func TestAtDeal(t *testing.T) {
	hand := toolkit.Of(card(engine.Two, engine.Clubs), card(engine.Ace, engine.Spades), card(engine.Nine, engine.Hearts))
	want := toolkit.Table{
		Me: 2, Trump: engine.TrumpHearts, Unseen: toolkit.Deck &^ hand,
		Held: [engine.Seats]int{3, 3, 3, 3}, Undealt: 40,
	}
	if got := toolkit.AtDeal(2, hand, 3, engine.TrumpHearts); got != want {
		t.Errorf("AtDeal = %+v, want %+v", got, want)
	}
}

// A seat has seen its hand and every card played, and a seat that did not
// follow the suit led is known to hold none of it.
func TestInPlay(t *testing.T) {
	cq, ck := card(engine.Queen, engine.Clubs), card(engine.King, engine.Clubs)
	c10, d7 := card(engine.Ten, engine.Clubs), card(engine.Seven, engine.Diamonds)
	// Seat 1 led hearts and seat 2 won; seats 3 and 0 did not follow.
	d4, h5 := card(engine.Four, engine.Diamonds), card(engine.Five, engine.Hearts)
	h9, s2 := card(engine.Nine, engine.Hearts), card(engine.Two, engine.Spades)
	view := engine.PlayingView{
		RoundView: engine.RoundView{
			HandSize: 3, CardsHeld: [engine.Seats]int{2, 2, 1, 1}, Hand: []engine.Card{cq, ck},
		},
		Trump:  engine.NoTrumps,
		Tricks: []engine.Trick{{Leader: 1, Cards: [engine.Seats]engine.Card{d4, h5, h9, s2}, Winner: 2}},
		// Seat 2 has led clubs and seat 3 has not followed.
		Leader: 2,
		Plays:  []engine.Card{c10, d7},
	}
	got := toolkit.InPlay(view, 0)

	// Void is indexed by seat, then by suit counted from clubs.
	var void [engine.Seats][toolkit.Suits]bool
	void[0][2] = true // hearts
	void[3][2] = true
	void[3][0] = true // clubs
	want := toolkit.Table{
		Me: 0, Trump: engine.NoTrumps,
		Unseen: toolkit.Deck &^ toolkit.Of(cq, ck, d4, h5, h9, s2, c10, d7),
		Void:   void, Held: [engine.Seats]int{2, 2, 1, 1}, Undealt: 40,
	}
	if got != want {
		t.Fatalf("InPlay = %+v, want %+v", got, want)
	}

	if !got.IsVoid(3, engine.Clubs) || got.IsVoid(2, engine.Clubs) {
		t.Error("IsVoid: seat 3 is void in clubs and seat 2 is not")
	}
	// The seat's own void in hearts is not an opponent's.
	if n := got.OpponentsVoid(engine.Hearts); n != 1 {
		t.Errorf("OpponentsVoid(Hearts) = %d, want 1", n)
	}
	for suit, n := range map[engine.Suit]int{engine.Clubs: 10, engine.Diamonds: 11, engine.Hearts: 11, engine.Spades: 12} {
		if got.UnseenIn(suit) != n {
			t.Errorf("UnseenIn(%d) = %d, want %d", suit, got.UnseenIn(suit), n)
		}
	}
	// Above the nine of clubs only the jack and the ace are unseen.
	if n := got.UnseenAbove(card(engine.Nine, engine.Clubs)); n != 2 {
		t.Errorf("UnseenAbove(nine of clubs) = %d, want 2", n)
	}
}
