package engine

import (
	"slices"
	"testing"

	"pgregory.net/rapid"
)

func TestHandSizes(t *testing.T) {
	want := []int{
		13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
		2, 2, 2, 2,
		3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
	}
	if len(want) != Rounds {
		t.Fatalf("Rounds = %d, want %d", Rounds, len(want))
	}
	for i, size := range want {
		got, err := HandSize(i + 1)
		if err != nil || got != size {
			t.Errorf("HandSize(%d) = %d, %v; want %d", i+1, got, err, size)
		}
	}
	for _, round := range []int{-1, 0, Rounds + 1} {
		if got, err := HandSize(round); err == nil {
			t.Errorf("HandSize(%d) = %d, want an error", round, got)
		}
		if _, err := Deal(Seed{}, round); err == nil {
			t.Errorf("Deal(round %d) returned no error", round)
		}
	}
}

func drawSeed(t *rapid.T) Seed {
	return Seed(rapid.SliceOfN(rapid.Byte(), len(Seed{}), len(Seed{})).Draw(t, "seed"))
}

func TestDealGivesEachSeatDistinctCards(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seed := drawSeed(t)
		round := rapid.IntRange(1, Rounds).Draw(t, "round")
		size, _ := HandSize(round)

		hands, err := Deal(seed, round)
		if err != nil {
			t.Fatalf("Deal: %v", err)
		}
		seen := make(map[Card]bool)
		for seat, hand := range hands {
			if len(hand) != size {
				t.Fatalf("seat %d holds %d cards, want %d", seat, len(hand), size)
			}
			if !slices.IsSortedFunc(hand, compareCards) {
				t.Fatalf("seat %d's hand is not sorted: %v", seat, hand)
			}
			for _, c := range hand {
				if !c.Valid() {
					t.Fatalf("seat %d holds invalid card %#v", seat, c)
				}
				if seen[c] {
					t.Fatalf("%v was dealt twice", c)
				}
				seen[c] = true
			}
		}
	})
}

func TestDealIsRepeatable(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seed := drawSeed(t)
		round := rapid.IntRange(1, Rounds).Draw(t, "round")

		first, _ := Deal(seed, round)
		second, _ := Deal(seed, round)
		for seat := range first {
			if !slices.Equal(first[seat], second[seat]) {
				t.Fatalf("seat %d was dealt %v, then %v", seat, first[seat], second[seat])
			}
		}
		if a, b := FirstDealer(seed), FirstDealer(seed); a != b {
			t.Fatalf("FirstDealer gave %d, then %d", a, b)
		}
	})
}

// A hand must not carry over from one round to the next, nor repeat when two
// rounds share a hand size.
func TestRoundsDealDifferently(t *testing.T) {
	seed := pinnedSeed()
	for round := 1; round < Rounds; round++ {
		a, _ := Deal(seed, round)
		b, _ := Deal(seed, round+1)
		n := min(len(a[0]), len(b[0]))
		same := true
		for seat := range a {
			same = same && slices.Equal(a[seat][:n], b[seat][:n])
		}
		if same {
			t.Errorf("rounds %d and %d deal the same cards", round, round+1)
		}
	}
}

func TestFirstDealerIsAValidSeatAndVaries(t *testing.T) {
	seen := make(map[Seat]bool)
	for i := range 64 {
		seat := FirstDealer(Seed{0: byte(i)})
		if !seat.Valid() {
			t.Fatalf("FirstDealer = %d", seat)
		}
		seen[seat] = true
	}
	if len(seen) != Seats {
		t.Errorf("64 seeds chose only seats %v as first dealer", seen)
	}
}

func TestBelowStaysInRange(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		src := newStream(drawSeed(t), "test", 0)
		n := rapid.Uint64Range(1, 1<<63+12345).Draw(t, "n")
		for range 40 {
			if v := src.below(n); v >= n {
				t.Fatalf("below(%d) = %d", n, v)
			}
		}
	})
}

func pinnedSeed() Seed {
	var seed Seed
	for i := range seed {
		seed[i] = byte(i)
	}
	return seed
}

// These values pin the permanent deal format. Stored games keep no hands and
// recompute them from the seed, so a failure here means a change would alter
// games already played. Do not update the expected values to make it pass.
func TestDealFormatIsPinned(t *testing.T) {
	seed := pinnedSeed()

	if got := FirstDealer(seed); got != pinnedFirstDealer {
		t.Errorf("FirstDealer = %d, want %d", got, pinnedFirstDealer)
	}
	for round, want := range pinnedDeals {
		hands, err := Deal(seed, round)
		if err != nil {
			t.Fatalf("Deal(round %d): %v", round, err)
		}
		for seat, hand := range hands {
			got := make([]string, len(hand))
			for i, c := range hand {
				got[i] = c.String()
			}
			if !slices.Equal(got, want[seat]) {
				t.Errorf("round %d seat %d:\n got %q\nwant %q", round, seat, got, want[seat])
			}
		}
	}
}

const pinnedFirstDealer Seat = 1

var pinnedDeals = map[int][Seats][]string{
	1: {
		{"3C", "8C", "AC", "4D", "5D", "5H", "7H", "TH", "JH", "2S", "5S", "7S", "JS"},
		{"5C", "JC", "QC", "2D", "6D", "7D", "TD", "AD", "2H", "3S", "4S", "QS", "KS"},
		{"6C", "KC", "3D", "8D", "9D", "QD", "3H", "4H", "6H", "KH", "6S", "9S", "AS"},
		{"2C", "4C", "7C", "9C", "TC", "JD", "KD", "8H", "9H", "QH", "AH", "8S", "TS"},
	},
	12: {{"JD", "AD"}, {"QC", "6D"}, {"KC", "QH"}, {"JC", "9D"}},
	13: {{"TH", "JS"}, {"3C", "JD"}, {"QC", "KH"}, {"4D", "6D"}},
}
