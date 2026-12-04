package engine

import (
	"testing"

	"pgregory.net/rapid"
)

func TestDeckHoldsEveryCardOnce(t *testing.T) {
	seen := make(map[Card]bool)
	for _, c := range newDeck() {
		if !c.Valid() {
			t.Fatalf("deck holds invalid card %v", c)
		}
		if seen[c] {
			t.Fatalf("deck holds %v twice", c)
		}
		seen[c] = true
	}
	if len(seen) != DeckSize {
		t.Fatalf("deck holds %d distinct cards, want %d", len(seen), DeckSize)
	}
}

func TestCardTextRoundTrips(t *testing.T) {
	for _, c := range newDeck() {
		got, err := ParseCard(c.String())
		if err != nil {
			t.Fatalf("ParseCard(%q): %v", c.String(), err)
		}
		if got != c {
			t.Fatalf("ParseCard(%q) = %v, want %v", c.String(), got, c)
		}
	}
}

// The text form is stored with every game, so its letters are pinned here.
func TestCardTextForm(t *testing.T) {
	tests := []struct {
		card Card
		text string
	}{
		{Card{Two, Clubs}, "2C"},
		{Card{Nine, Diamonds}, "9D"},
		{Card{Ten, Hearts}, "TH"},
		{Card{Jack, Clubs}, "JC"},
		{Card{Queen, Spades}, "QS"},
		{Card{King, Diamonds}, "KD"},
		{Card{Ace, Hearts}, "AH"},
	}
	for _, tt := range tests {
		if got := tt.card.String(); got != tt.text {
			t.Errorf("%#v.String() = %q, want %q", tt.card, got, tt.text)
		}
		got, err := ParseCard(tt.text)
		if err != nil || got != tt.card {
			t.Errorf("ParseCard(%q) = %v, %v; want %v", tt.text, got, err, tt.card)
		}
	}
}

func TestParseCardRejectsBadText(t *testing.T) {
	for _, text := range []string{"", "Q", "QSS", "qs", "SQ", "1S", "10S", "QX", " QS", "Q♠"} {
		if got, err := ParseCard(text); err == nil {
			t.Errorf("ParseCard(%q) = %v, want an error", text, got)
		}
	}
}

// Whatever text arrives, ParseCard either refuses it or returns a real card
// whose text form is exactly the input.
func TestParseCardAcceptsOnlyExactText(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := rapid.OneOf(
			rapid.String(),
			rapid.StringMatching(`[2-9TJQKA1tjqka][CDHScdhsX]`),
		).Draw(t, "text")
		c, err := ParseCard(text)
		if err != nil {
			return
		}
		if !c.Valid() {
			t.Fatalf("ParseCard(%q) returned invalid card %#v", text, c)
		}
		if c.String() != text {
			t.Fatalf("ParseCard(%q) returned %v", text, c)
		}
	})
}

func TestInvalidCardTextDoesNotParse(t *testing.T) {
	for _, c := range []Card{{}, {Rank: Ace}, {Suit: Spades}, {Rank: 15, Suit: Spades}, {Rank: Two, Suit: 5}} {
		if c.Valid() {
			t.Errorf("%#v.Valid() = true", c)
		}
		if got, err := ParseCard(c.String()); err == nil {
			t.Errorf("text of %#v parsed as %v", c, got)
		}
	}
}

func TestSeatNextGoesClockwise(t *testing.T) {
	want := map[Seat]Seat{0: 1, 1: 2, 2: 3, 3: 0}
	for seat, next := range want {
		if got := seat.Next(); got != next {
			t.Errorf("Seat(%d).Next() = %d, want %d", seat, got, next)
		}
	}
	if Seat(Seats).Valid() {
		t.Errorf("Seat(%d).Valid() = true", Seats)
	}
}
