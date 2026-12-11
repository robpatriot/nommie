//go:build integration

package storage_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

type seatRow struct {
	Seat        int
	Kind        string
	UserID      *int64
	Joined      *int
	Personality *string
	Difficulty  *string
}

type roundRow struct {
	Number int
	Dealer int
	Trump  *string
}

type bidRow struct{ Round, Position, Seat, Tricks int }

type trickRow struct {
	Round, Number, Leader int
	Winner                *int
}

type playRow struct {
	Round, Trick, Position, Seat int
	Card                         string
}

type scoreRow struct{ Round, Seat, TricksWon, Score int }

type resultRow struct {
	Seat, Score int
	Won         bool
}

func collect[T any](t tb, tx pgx.Tx, sql string, args ...any) []T {
	rows, err := tx.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

var trumpByName = map[string]engine.Trump{
	"clubs":     engine.TrumpClubs,
	"diamonds":  engine.TrumpDiamonds,
	"hearts":    engine.TrumpHearts,
	"spades":    engine.TrumpSpades,
	"no_trumps": engine.NoTrumps,
}

var phaseByName = map[string]engine.Phase{
	"pregame":         engine.PhasePregame,
	"bidding":         engine.PhaseBidding,
	"trump_selection": engine.PhaseTrumpSelection,
	"playing":         engine.PhasePlaying,
	"finished":        engine.PhaseFinished,
	"abandoned":       engine.PhaseAbandoned,
}

// checkDerived reads the facts of a stored game with SQL, replays them through
// the engine from the stored seed, and requires every stored value that follows
// from a rule to match the replay: each round's dealer, each trick's
// leader and winner, each round's scores, the game's phase, and a finished
// game's result.
func checkDerived(t tb, tx pgx.Tx, id storage.GameID) {
	ctx := t.Context()
	var seedBytes []byte
	var phase string
	err := tx.QueryRow(ctx, "SELECT seed, phase::text FROM games WHERE id = $1", id).Scan(&seedBytes, &phase)
	if err != nil {
		t.Fatalf("reading the game row: %v", err)
	}
	seed := engine.Seed(seedBytes)

	var seats [engine.Seats]engine.Occupant
	for _, s := range collect[seatRow](t, tx,
		`SELECT seat, kind::text, user_id, joined, ai_personality, ai_difficulty
		   FROM game_seats WHERE game_id = $1 ORDER BY seat`, id) {
		var original engine.Human
		if s.UserID != nil {
			original = engine.Human{Player: engine.PlayerID(*s.UserID), Joined: *s.Joined}
		}
		if s.Kind == "human" {
			seats[s.Seat] = original
		} else {
			seats[s.Seat] = engine.AI{Personality: *s.Personality, Difficulty: *s.Difficulty, Original: original}
		}
	}
	rounds := collect[roundRow](t, tx, "SELECT number, dealer, trump::text FROM rounds WHERE game_id = $1 ORDER BY number", id)
	bids := collect[bidRow](t, tx, "SELECT round, position, seat, tricks FROM bids WHERE game_id = $1 ORDER BY round, position", id)
	tricks := collect[trickRow](t, tx, "SELECT round, number, leader, winner FROM tricks WHERE game_id = $1 ORDER BY round, number", id)
	plays := collect[playRow](t, tx, "SELECT round, trick, position, seat, card FROM plays WHERE game_id = $1 ORDER BY round, trick, position", id)
	scores := collect[scoreRow](t, tx, "SELECT round, seat, tricks_won, score FROM round_scores WHERE game_id = $1 ORDER BY round, seat", id)
	results := collect[resultRow](t, tx, "SELECT seat, score, won FROM game_results WHERE game_id = $1 ORDER BY seat", id)

	start, _, err := engine.StartWithoutPregame(seed, seats)
	if err != nil {
		t.Fatalf("starting the replay: %v", err)
	}
	var state engine.State = start
	var events []engine.Event
	var finished *engine.GameFinished
	apply := func(seat int, action engine.Action) {
		var err error
		state, events, err = engine.Apply(state, engine.Seat(seat), action)
		if err != nil {
			t.Fatalf("the replay refused seat %d's %+v: %v", seat, action, err)
		}
	}

	for _, r := range rounds {
		bidding, ok := state.(engine.Bidding)
		if !ok || bidding.Number != r.Number {
			t.Fatalf("the replay is in %+v where round %d begins", state, r.Number)
		}
		if int(bidding.Dealer) != r.Dealer {
			t.Fatalf("round %d: stored dealer %d, replay dealer %d", r.Number, r.Dealer, bidding.Dealer)
		}
		for _, b := range bids {
			if b.Round == r.Number {
				apply(b.Seat, engine.Bid{Tricks: b.Tricks})
			}
		}
		var scored *engine.RoundScored
		if r.Trump != nil {
			seat, ok := engine.ToAct(state)
			if !ok {
				t.Fatalf("round %d: nobody is to choose trump in the replay", r.Number)
			}
			apply(int(seat), engine.ChooseTrump{Trump: trumpByName[*r.Trump]})
			for _, tr := range tricks {
				if tr.Round != r.Number {
					continue
				}
				playing, ok := state.(engine.Playing)
				if !ok {
					t.Fatalf("round %d trick %d: the replay is in %+v", r.Number, tr.Number, state)
				}
				if int(playing.Leader) != tr.Leader {
					t.Fatalf("round %d trick %d: stored leader %d, replay leader %d", r.Number, tr.Number, tr.Leader, playing.Leader)
				}
				var won *engine.TrickWon
				for _, p := range plays {
					if p.Round != r.Number || p.Trick != tr.Number {
						continue
					}
					card, err := engine.ParseCard(p.Card)
					if err != nil {
						t.Fatalf("round %d trick %d: stored card %q: %v", r.Number, tr.Number, p.Card, err)
					}
					apply(p.Seat, engine.PlayCard{Card: card})
					for _, e := range events {
						if e, ok := e.(engine.TrickWon); ok {
							won = &e
						}
						if e, ok := e.(engine.RoundScored); ok {
							scored = &e
						}
						if e, ok := e.(engine.GameFinished); ok {
							finished = &e
						}
					}
				}
				switch {
				case tr.Winner == nil && won != nil:
					t.Fatalf("round %d trick %d: the replay completes a trick that has no stored winner", r.Number, tr.Number)
				case tr.Winner != nil && won == nil:
					t.Fatalf("round %d trick %d: stored winner %d, but the replay has not completed the trick", r.Number, tr.Number, *tr.Winner)
				case tr.Winner != nil && int(won.Trick.Winner) != *tr.Winner:
					t.Fatalf("round %d trick %d: stored winner %d, replay winner %d", r.Number, tr.Number, *tr.Winner, won.Trick.Winner)
				}
			}
		}

		var stored []scoreRow
		for _, s := range scores {
			if s.Round == r.Number {
				stored = append(stored, s)
			}
		}
		switch {
		case scored == nil && len(stored) != 0:
			t.Fatalf("round %d has %d stored scores, but the replay has not scored it", r.Number, len(stored))
		case scored != nil && len(stored) != engine.Seats:
			t.Fatalf("round %d is scored in the replay and has %d stored scores", r.Number, len(stored))
		case scored != nil:
			if scored.Number != r.Number {
				t.Fatalf("round %d: the replay scored round %d", r.Number, scored.Number)
			}
			for _, s := range stored {
				if scored.Result.Tricks[s.Seat] != s.TricksWon || scored.Result.Scores[s.Seat] != s.Score {
					t.Fatalf("round %d seat %d: stored tricks %d score %d, replay tricks %d score %d",
						r.Number, s.Seat, s.TricksWon, s.Score, scored.Result.Tricks[s.Seat], scored.Result.Scores[s.Seat])
				}
			}
		}
	}

	switch {
	case finished == nil && len(results) != 0:
		t.Fatalf("the game has %d stored results, but the replay has not finished it", len(results))
	case finished != nil && len(results) != engine.Seats:
		t.Fatalf("the replay finishes the game and it has %d stored results", len(results))
	case finished != nil:
		for _, r := range results {
			won := slices.Contains(finished.Winners, engine.Seat(r.Seat))
			if r.Score != finished.Totals[r.Seat] || r.Won != won {
				t.Fatalf("seat %d: stored score %d won %t, replay score %d won %t",
					r.Seat, r.Score, r.Won, finished.Totals[r.Seat], won)
			}
		}
	}

	if phase == "abandoned" {
		// An abandoned game stops wherever its last human left it.
		if state.Phase() == engine.PhaseFinished {
			t.Fatalf("the game is stored as abandoned but its replay is finished")
		}
		return
	}
	if state.Phase() != phaseByName[phase] {
		t.Fatalf("stored phase %q, replay phase %d", phase, state.Phase())
	}
}

func TestDerivedValuesMatchReplayAtEveryStage(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	// A seed of its own gives a game whose moves are chosen independently of
	// the other tests. Each stop falls in a different phase or at a different
	// point of a trick or a round.
	for _, moves := range []int{0, 1, 3, 4, 5, 6, 9, 10, 56, 57, 58, 70, 120} {
		h, _ := startedGameAfter(t, tx, 40+moves, moves)
		checkDerived(t, tx, h.g.ID)
	}
}

func TestDerivedValuesMatchReplayWhenAbandoned(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	for _, moves := range []int{0, 2, 4, 5, 8, 60} {
		h, users := startedGameAfter(t, tx, 60+moves, moves)
		for _, u := range users {
			h.must(u, engine.Leave{StandIn: standIn})
		}
		if h.g.State.Phase() != engine.PhaseAbandoned {
			t.Fatalf("after %d moves and both humans leaving, the game is in phase %d", moves, h.g.State.Phase())
		}
		checkDerived(t, tx, h.g.ID)
	}
}

func TestDerivedValuesMatchReplayAfterLeavingAndReturning(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	h, users := startedGameAfter(t, tx, 77, 14)
	h.must(users[1], engine.Leave{StandIn: standIn})
	h.play(rand.New(rand.NewPCG(5, 5)), 30)
	h.must(users[1], engine.TakeSeatBack{})
	h.play(rand.New(rand.NewPCG(6, 6)), 30)
	checkDerived(t, tx, h.g.ID)
}
