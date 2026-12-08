//go:build integration

package storage_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// lastTrickOf returns the last trick a started game's state carries.
func lastTrickOf(state engine.State) (*engine.Trick, bool) {
	switch s := state.(type) {
	case engine.Bidding:
		return s.LastTrick, true
	case engine.TrumpSelection:
		return s.LastTrick, true
	case engine.Playing:
		return s.LastTrick, true
	case engine.Finished:
		return s.LastTrick, true
	case engine.Pregame, engine.Abandoned:
	}
	return nil, false
}

// specHandSizes is the hand size of each round, from docs/game-rules.md.
var specHandSizes = [engine.Rounds]int{
	13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3,
	2, 2, 2, 2,
	3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13,
}

// trickWinner returns which of the four cards, in the order played, wins: the
// highest trump if one was played, else the highest card of the suit led.
func trickWinner(order [engine.Seats]engine.Card, trump engine.Trump) int {
	suit, hasTrump := engine.Clubs, false
	switch trump {
	case engine.TrumpClubs:
		suit, hasTrump = engine.Clubs, true
	case engine.TrumpDiamonds:
		suit, hasTrump = engine.Diamonds, true
	case engine.TrumpHearts:
		suit, hasTrump = engine.Hearts, true
	case engine.TrumpSpades:
		suit, hasTrump = engine.Spades, true
	case engine.NoTrumps:
	}
	best := 0
	for i := 1; i < len(order); i++ {
		c, b := order[i], order[best]
		switch {
		case c.Suit == b.Suit:
			if c.Rank > b.Rank {
				best = i
			}
		case hasTrump && c.Suit == suit:
			best = i
		}
	}
	return best
}

// A game saved and loaded back holds the last trick of the round completed
// most recently: nil before any round is, then the final trick of each round
// as the cards of the game say, through the bidding of the next round and the
// rest, to the finished game.
func TestTheLastTrickIsStoredAndLoadedBack(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 2; n++ {
		t.Run(fmt.Sprint("seed ", n), func(t *testing.T) {
			t.Parallel()
			tx := testdb.Tx(t)
			h, _ := startedTable(t, tx, seedFrom(40+n), 2)
			rng := rand.New(rand.NewPCG(uint64(n), 5))

			if last, ok := lastTrickOf(h.g.State); !ok || last != nil {
				t.Fatalf("a game at its start has the last trick %v (started: %v)", last, ok)
			}

			var (
				want       *engine.Trick
				round      int
				trump      engine.Trump
				leader     engine.Seat
				bySeat     [engine.Seats]engine.Card
				order      [engine.Seats]engine.Card
				played     int
				tricksDone int
				completed  int
			)
			start, ok := h.g.State.(engine.Bidding)
			if !ok {
				t.Fatalf("a started game is %T", h.g.State)
			}
			dealer := start.Dealer
			leader = (dealer + 1) % engine.Seats

			for moves := 0; ; moves++ {
				seat, due := engine.ToAct(h.g.State)
				if !due {
					break
				}
				legal := engine.LegalActions(h.g.State)
				action := legal[rng.IntN(len(legal))]
				h.move(seat, action)

				switch a := action.(type) {
				case engine.Bid:
				case engine.ChooseTrump:
					trump = a.Trump
				case engine.PlayCard:
					bySeat[seat] = a.Card
					order[played] = a.Card
					played++
					if played == engine.Seats {
						winner := (leader + engine.Seat(trickWinner(order, trump))) % engine.Seats
						tricksDone++
						if tricksDone == specHandSizes[round] {
							want = &engine.Trick{Leader: leader, Cards: bySeat, Winner: winner}
							completed++
							round++
							dealer = (dealer + 1) % engine.Seats
							leader = (dealer + 1) % engine.Seats
							tricksDone = 0
						} else {
							leader = winner
						}
						played = 0
						bySeat = [engine.Seats]engine.Card{}
					}
				}

				// h.g is what was loaded back from the database.
				got, ok := lastTrickOf(h.g.State)
				if !ok {
					t.Fatalf("after %d moves the game is %T", moves+1, h.g.State)
				}
				switch {
				case got == nil && want == nil:
				case got == nil || want == nil:
					t.Fatalf("after %d moves (round %d, %d complete) the loaded last trick is %v, want %v", moves+1, round+1, completed, got, want)
				case *got != *want:
					t.Fatalf("after %d moves (round %d, %d complete) the loaded last trick is %+v, want %+v", moves+1, round+1, completed, *got, *want)
				}
			}
			if completed != engine.Rounds {
				t.Fatalf("%d rounds completed, want %d", completed, engine.Rounds)
			}
			fin, ok := h.g.State.(engine.Finished)
			if !ok {
				t.Fatalf("the game ended in %T", h.g.State)
			}
			if fin.LastTrick == nil || *fin.LastTrick != *want {
				t.Fatalf("the finished game's last trick is %v, want round 26's %+v", fin.LastTrick, *want)
			}

			// Loaded again, as another request would.
			again, err := storage.Load(t.Context(), tx, h.g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if last, _ := lastTrickOf(again.State); last == nil || *last != *want {
				t.Fatalf("loaded again, the last trick is %v, want %+v", last, *want)
			}
		})
	}
}
