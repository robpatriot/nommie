package simulator

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
)

func parseHand(t *testing.T, s string) []engine.Card {
	t.Helper()
	var hand []engine.Card
	for _, field := range strings.Fields(s) {
		c, err := engine.ParseCard(field)
		if err != nil {
			t.Fatal(err)
		}
		hand = append(hand, c)
	}
	return hand
}

// The kinds of a card follow from its hand and the trump alone, as the
// report defines them.
func TestClassifyGivesTheKindsOfACard(t *testing.T) {
	t.Parallel()
	const hand = "AS QS 2S KH JH 3H 4H 5H 9D"
	tests := []struct {
		card   string
		trump  engine.Trump
		suit   SuitKind
		rank   RankKind
		length LengthBand
	}{
		// With the ace and queen of a suit in one hand, the ace is top and
		// the queen second: only the king is higher and elsewhere.
		{"AS", engine.TrumpSpades, SuitTrump, RankTop, LengthMedium},
		{"QS", engine.TrumpSpades, SuitTrump, RankSecond, LengthMedium},
		// Ten higher spades, two of them in the hand.
		{"2S", engine.TrumpSpades, SuitTrump, RankLow, LengthMedium},
		{"KH", engine.TrumpSpades, SuitSide, RankSecond, LengthLong},
		{"JH", engine.TrumpSpades, SuitSide, RankThird, LengthLong},
		{"3H", engine.TrumpSpades, SuitSide, RankLow, LengthLong},
		{"9D", engine.TrumpSpades, SuitSide, RankLow, LengthShort},
		{"9D", engine.TrumpDiamonds, SuitTrump, RankLow, LengthShort},
		{"AS", engine.NoTrumps, SuitPlain, RankTop, LengthMedium},
		{"KH", engine.NoTrumps, SuitPlain, RankSecond, LengthLong},
	}
	cards := parseHand(t, hand)
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.card, " ", tt.trump), func(t *testing.T) {
			t.Parallel()
			card := parseHand(t, tt.card)[0]
			suit, rank, length := classify(card, cards, tt.trump)
			if suit != tt.suit || rank != tt.rank || length != tt.length {
				t.Errorf("classify = %v, %v, %v; want %v, %v, %v", suit, rank, length, tt.suit, tt.rank, tt.length)
			}
		})
	}
}

// Every band of length, at its edges.
func TestClassifyBandsTheLength(t *testing.T) {
	t.Parallel()
	tests := []struct {
		hand string
		want LengthBand
	}{
		{"AC", LengthShort},
		{"AC KC", LengthShort},
		{"AC KC QC", LengthMedium},
		{"AC KC QC JC", LengthMedium},
		{"AC KC QC JC TC", LengthLong},
		{"AC KC QC JC TC 9C 8C 7C 6C 5C 4C 3C 2C", LengthLong},
	}
	for _, tt := range tests {
		cards := parseHand(t, tt.hand)
		if _, _, got := classify(cards[0], cards, engine.NoTrumps); got != tt.want {
			t.Errorf("hand %s: length %v, want %v", tt.hand, got, tt.want)
		}
	}
}

// The third card down of a suit, with neither above it in the hand, is
// third; with one of them in the hand, second.
func TestClassifyCountsOnlyTheHigherCardsElsewhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		hand string
		want RankKind
	}{
		{"QC", RankThird},
		{"QC AC", RankSecond},
		{"QC AC KC", RankTop},
		{"JC", RankLow},
		{"JC KC", RankThird},
	}
	for _, tt := range tests {
		cards := parseHand(t, tt.hand)
		if _, got, _ := classify(cards[0], cards, engine.NoTrumps); got != tt.want {
			t.Errorf("hand %s: rank %v, want %v", tt.hand, got, tt.want)
		}
	}
}
