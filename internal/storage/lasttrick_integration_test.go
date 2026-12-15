//go:build integration

package storage_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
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

// lastTrickModel is what the test knows of a game, from the rules and not
// from the loader: the round in play (counted from zero), how many rounds are
// complete, who dealt the round in play, and the final trick of the round
// completed most recently.
type lastTrickModel struct {
	round     int
	completed int
	dealer    engine.Seat
	want      *engine.Trick
}

// storedTrick reads the final trick of the round from the rows of tricks and
// plays, with SQL.
func storedTrick(t tb, tx pgx.Tx, id storage.GameID, round int) *engine.Trick {
	ctx := t.Context()
	var number, leader, winner int
	err := tx.QueryRow(ctx,
		"SELECT number, leader, winner FROM tricks WHERE game_id = $1 AND round = $2 ORDER BY number DESC LIMIT 1",
		id, round).Scan(&number, &leader, &winner)
	if err != nil {
		t.Fatalf("reading the final trick of round %d: %v", round, err)
	}
	rows, err := tx.Query(ctx,
		"SELECT seat, card FROM plays WHERE game_id = $1 AND round = $2 AND trick = $3 ORDER BY position",
		id, round, number)
	if err != nil {
		t.Fatalf("reading the cards of round %d's final trick: %v", round, err)
	}
	type play struct {
		Seat int
		Card string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[play])
	if err != nil {
		t.Fatalf("reading the cards of round %d's final trick: %v", round, err)
	}
	if len(list) != engine.Seats {
		t.Fatalf("round %d's final trick has %d stored cards, want %d", round, len(list), engine.Seats)
	}
	trick := engine.Trick{Leader: engine.Seat(leader), Winner: engine.Seat(winner)}
	for _, p := range list {
		card, err := engine.ParseCard(p.Card)
		if err != nil {
			t.Fatalf("round %d's final trick: stored card %q: %v", round, p.Card, err)
		}
		trick.Cards[p.Seat] = card
	}
	return &trick
}

// modelAtRound reads the model for a stored game at the start of round n's
// bidding from its rows, with SQL: round n's dealer and the final trick of
// round n-1.
func modelAtRound(t tb, tx pgx.Tx, id storage.GameID, n int) lastTrickModel {
	var dealer int
	if err := tx.QueryRow(t.Context(), "SELECT dealer FROM rounds WHERE game_id = $1 AND number = $2", id, n).Scan(&dealer); err != nil {
		t.Fatalf("reading round %d's dealer: %v", n, err)
	}
	return lastTrickModel{
		round:     n - 1,
		completed: n - 1,
		dealer:    engine.Seat(dealer),
		want:      storedTrick(t, tx, id, n-1),
	}
}

// followLastTrick plays random legal moves from the table's state until done
// holds, checking after every move that the loaded game carries the last trick
// the model says, and returns the model as it ends.
func followLastTrick(t *testing.T, h *table, rng *rand.Rand, m lastTrickModel, done func(engine.State) bool) lastTrickModel {
	t.Helper()
	var (
		trump      engine.Trump
		bySeat     [engine.Seats]engine.Card
		order      [engine.Seats]engine.Card
		played     int
		tricksDone int
	)
	leader := (m.dealer + 1) % engine.Seats

	check := func(moves int) {
		t.Helper()
		// h.g is what was loaded back from the database.
		got, ok := lastTrickOf(h.g.State)
		if !ok {
			t.Fatalf("after %d moves the game is %T", moves, h.g.State)
		}
		switch {
		case got == nil && m.want == nil:
		case got == nil || m.want == nil:
			t.Fatalf("after %d moves (round %d, %d complete) the loaded last trick is %v, want %v", moves, m.round+1, m.completed, got, m.want)
		case *got != *m.want:
			t.Fatalf("after %d moves (round %d, %d complete) the loaded last trick is %+v, want %+v", moves, m.round+1, m.completed, *got, *m.want)
		}
	}
	check(0)

	for moves := 0; !done(h.g.State); moves++ {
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
				if tricksDone == specHandSizes[m.round] {
					m.want = &engine.Trick{Leader: leader, Cards: bySeat, Winner: winner}
					m.completed++
					m.round++
					m.dealer = (m.dealer + 1) % engine.Seats
					leader = (m.dealer + 1) % engine.Seats
					tricksDone = 0
				} else {
					leader = winner
				}
				played = 0
				bySeat = [engine.Seats]engine.Card{}
			}
		}
		check(moves + 1)
	}
	return m
}

// A game saved and loaded back holds the last trick of the round completed
// most recently: nil before any round is, then the final trick of each round
// as the cards of the game say, through the bidding of the next round and the
// rest, to the finished game. Three stretches are followed move by move: round
// 1 from the start of a new game, the last two-card round into round 17, and
// the last round to the finish. The second and third begin from copies of a
// finished game, whose model is read from its stored rows.
func TestTheLastTrickIsStoredAndLoadedBack(t *testing.T) {
	t.Parallel()
	at := day(2022, 6, 1)
	for n := 1; n <= 2; n++ {
		t.Run(fmt.Sprint("round 1, seed ", n), func(t *testing.T) {
			t.Parallel()
			tx := testdb.Tx(t)
			h, _ := startedTable(t, tx, seedFrom(40+n), 2)
			if last, ok := lastTrickOf(h.g.State); !ok || last != nil {
				t.Fatalf("a game at its start has the last trick %v (started: %v)", last, ok)
			}
			start, ok := h.g.State.(engine.Bidding)
			if !ok {
				t.Fatalf("a started game is %T", h.g.State)
			}
			m := followLastTrick(t, h, rand.New(rand.NewPCG(uint64(n), 5)),
				lastTrickModel{dealer: start.Dealer}, storagetest.RoundBegun(2))
			if m.completed != 1 || m.want == nil {
				t.Fatalf("%d rounds completed, want 1", m.completed)
			}
		})
	}
	t.Run("round 15 to round 17", func(t *testing.T) {
		t.Parallel()
		tx := testdb.Tx(t)
		g, _ := copied(t, tx, 15, at)
		m := followLastTrick(t, tableFrom(t, tx, g), rand.New(rand.NewPCG(15, 5)),
			modelAtRound(t, tx, g.ID, 15), storagetest.RoundBegun(17))
		if m.completed != 16 {
			t.Fatalf("%d rounds completed, want 16", m.completed)
		}
	})
	t.Run("round 26 to the finish", func(t *testing.T) {
		t.Parallel()
		tx := testdb.Tx(t)
		g, _ := copied(t, tx, 26, at)
		h := tableFrom(t, tx, g)
		m := followLastTrick(t, h, rand.New(rand.NewPCG(26, 5)),
			modelAtRound(t, tx, g.ID, 26), storagetest.Finished)
		if m.completed != engine.Rounds {
			t.Fatalf("%d rounds completed, want %d", m.completed, engine.Rounds)
		}
		fin, ok := h.g.State.(engine.Finished)
		if !ok {
			t.Fatalf("the game ended in %T", h.g.State)
		}
		if fin.LastTrick == nil || *fin.LastTrick != *m.want {
			t.Fatalf("the finished game's last trick is %v, want round 26's %+v", fin.LastTrick, *m.want)
		}

		// Loaded again, as another request would.
		again, err := storage.Load(t.Context(), tx, h.g.ID)
		if err != nil {
			t.Fatal(err)
		}
		if last, _ := lastTrickOf(again.State); last == nil || *last != *m.want {
			t.Fatalf("loaded again, the last trick is %v, want %+v", last, *m.want)
		}
	})
}
