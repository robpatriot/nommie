package engine

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
)

// Rounds is the number of rounds in a game.
const Rounds = 26

// handSizes holds the number of cards each player is dealt in each round.
var handSizes = [Rounds]int{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

// HandSize returns the number of cards each player holds at the start of the
// given round. Rounds are numbered from 1 to Rounds.
func HandSize(round int) (int, error) {
	if round < 1 || round > Rounds {
		return 0, fmt.Errorf("round %d is outside 1 to %d", round, Rounds)
	}
	return handSizes[round-1], nil
}

// Seed is the source of everything random in one game: the first dealer and
// every round's deal. The caller generates it once when the game is created;
// the engine only derives values from it.
type Seed [32]byte

// Hands holds the cards of each seat, indexed by Seat.
type Hands [Seats][]Card

// Everything below defines a permanent format. Stored games keep no hands:
// they are recomputed from the seed, so any change to how a value is derived
// here would alter games already played. The pinned tests in deal_test.go fail
// on such a change.
//
// Each purpose has its own stream of bytes, drawn from SHA-256 in counter
// mode: block i is SHA-256(seed, label, round, i). Only the hash is relied on,
// not a library shuffle or generator whose output could differ between Go
// versions.
const (
	labelDeal        = "nommie/deal/v1"
	labelFirstDealer = "nommie/first-dealer/v1"
)

// Deal returns the four hands for the given round, each sorted by suit and
// then rank. It always returns the same hands for the same seed and round.
func Deal(seed Seed, round int) (Hands, error) {
	size, err := HandSize(round)
	if err != nil {
		return Hands{}, fmt.Errorf("dealing: %w", err)
	}

	deck := shuffledDeck(seed, round)
	var hands Hands
	for seat := range Seats {
		hand := slices.Clone(deck[seat*size : (seat+1)*size])
		slices.SortFunc(hand, compareCards)
		hands[seat] = hand
	}
	return hands, nil
}

// shuffledDeck returns the whole deck in the round's shuffled order. The cards
// past the four hands are never dealt.
func shuffledDeck(seed Seed, round int) [DeckSize]Card {
	deck := newDeck()
	src := newStream(seed, labelDeal, round)
	// Fisher-Yates: every ordering of the deck is equally likely.
	for i := DeckSize - 1; i > 0; i-- {
		j := src.below(uint64(i) + 1)
		deck[i], deck[j] = deck[j], deck[i]
	}
	return deck
}

// FirstDealer returns the seat that deals round 1.
func FirstDealer(seed Seed) Seat {
	src := newStream(seed, labelFirstDealer, 0)
	return Seat(src.below(Seats))
}

func compareCards(a, b Card) int {
	return cmp.Or(cmp.Compare(a.Suit, b.Suit), cmp.Compare(a.Rank, b.Rank))
}

// stream is a deterministic sequence of 64-bit values.
type stream struct {
	seed    Seed
	label   string
	round   uint64
	counter uint64
	block   [sha256.Size]byte
	used    int // bytes of block already consumed
}

func newStream(seed Seed, label string, round int) *stream {
	return &stream{seed: seed, label: label, round: uint64(round), used: sha256.Size}
}

func (s *stream) next() uint64 {
	if s.used == sha256.Size {
		h := sha256.New()
		h.Write(s.seed[:])
		h.Write([]byte(s.label))
		var nums [16]byte
		binary.BigEndian.PutUint64(nums[:8], s.round)
		binary.BigEndian.PutUint64(nums[8:], s.counter)
		h.Write(nums[:])
		h.Sum(s.block[:0])
		s.counter++
		s.used = 0
	}
	v := binary.BigEndian.Uint64(s.block[s.used:])
	s.used += 8
	return v
}

// below returns a value from 0 to n-1, each equally likely. Taking a plain
// remainder would favour low values, so draws from the uneven tail of the
// 64-bit range are thrown away and drawn again.
func (s *stream) below(n uint64) uint64 {
	// (2^64 - n) % n equals 2^64 % n: the number of values to discard.
	discard := -n % n
	for {
		if v := s.next(); v >= discard {
			return v % n
		}
	}
}
