package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// Load returns the game without locking it. It returns ErrNoGame if there is
// none with that id.
//
// It reads the game in several queries, so the transaction must give them all
// one view of the database: begin it at the repeatable read isolation level.
// At the default level each query sees the changes committed before it, and
// a move that lands between two of them gives a game that never existed: one
// version's number with the next version's cards.
func Load(ctx context.Context, tx pgx.Tx, id GameID) (Game, error) {
	q := db.New(tx)
	row, err := q.GetGame(ctx, int64(id))
	if err != nil {
		return Game{}, loadError(id, err)
	}
	return load(ctx, q, row)
}

// LoadForUpdate returns the game and locks it until the transaction ends: a
// second transaction that asks for the same game waits. It is how a change to
// a game begins. The lock keeps the game still while it is read, so
// any isolation level will do.
func LoadForUpdate(ctx context.Context, tx pgx.Tx, id GameID) (Game, error) {
	q := db.New(tx)
	row, err := q.LockGame(ctx, int64(id))
	if err != nil {
		return Game{}, loadError(id, err)
	}
	return load(ctx, q, db.GetGameRow(row))
}

func loadError(id GameID, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("loading game %d: %w", id, ErrNoGame)
	}
	return fmt.Errorf("loading game %d: %w", id, err)
}

// load is the one place that turns rows into the engine's state.
func load(ctx context.Context, q *db.Queries, row db.GetGameRow) (Game, error) {
	state, err := loadState(ctx, q, row)
	if err != nil {
		return Game{}, fmt.Errorf("loading game %d: %w", row.ID, err)
	}
	return Game{ID: GameID(row.ID), Name: row.Name, Version: row.Version, State: state}, nil
}

func loadState(ctx context.Context, q *db.Queries, row db.GetGameRow) (engine.State, error) {
	if len(row.Seed) != len(engine.Seed{}) {
		return nil, fmt.Errorf("the stored seed is %d bytes long", len(row.Seed))
	}
	seed := engine.Seed(row.Seed)
	host := engine.PlayerID(row.HostID.Int64)

	seatRows, err := q.ListSeats(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	var seats [engine.Seats]engine.Occupant
	var ready [engine.Seats]bool
	for _, r := range seatRows {
		if seats[r.Seat], err = occupantOf(r); err != nil {
			return nil, err
		}
		ready[r.Seat] = r.Ready
	}

	rounds, err := loadRounds(ctx, q, row.ID)
	if err != nil {
		return nil, err
	}

	if row.Phase == db.GamePhasePregame {
		if rounds.stored > 0 {
			return nil, fmt.Errorf("the game is in its pregame but has %d rounds", rounds.stored)
		}
		return engine.Pregame{Seed: seed, Host: host, Seats: seats, Ready: ready}, nil
	}

	for seat, occupant := range seats {
		if occupant == nil {
			return nil, fmt.Errorf("the game has started but seat %d is free", seat)
		}
	}
	game := engine.Game{Seed: seed, Seats: seats, Host: host, Completed: rounds.completed}
	if completed := len(rounds.completed); completed > 0 {
		if game.LastTrick, err = loadFinalTrick(ctx, q, row.ID, completed); err != nil {
			return nil, err
		}
	}

	switch row.Phase {
	case db.GamePhaseFinished:
		if rounds.current != nil || len(rounds.completed) != engine.Rounds {
			return nil, fmt.Errorf("the game is finished but has scores for %d of its %d rounds", len(rounds.completed), rounds.stored)
		}
		return engine.Finished{Game: game}, nil
	case db.GamePhaseAbandoned:
		// A round under way when the game was abandoned is not part of it.
		return engine.Abandoned{Game: game}, nil
	case db.GamePhaseBidding, db.GamePhaseTrumpSelection, db.GamePhasePlaying:
		if rounds.current == nil {
			return nil, fmt.Errorf("the game is in phase %q but has no round under way", row.Phase)
		}
		return loadRound(ctx, q, row, game, *rounds.current)
	case db.GamePhasePregame:
	}
	return nil, fmt.Errorf("stored phase %q is not a phase", row.Phase)
}

// storedRound is a round that has not been scored: its row and its bids in
// the order made.
//
// A bid and a played card each record both their place in the order and their
// seat. The loader uses whichever the engine's state holds and does not check
// one against the other: saying which seat acts at which place is the turn
// order, a rule.
type storedRound struct {
	number int
	dealer engine.Seat
	trump  db.NullTrump
	bids   []db.ListBidsRow
}

type storedRounds struct {
	// stored is how many rounds have a row.
	stored int
	// completed holds the rounds that have scores, which come first.
	completed []engine.RoundResult
	// current is the round after them, if there is one.
	current *storedRound
}

func loadRounds(ctx context.Context, q *db.Queries, id int64) (storedRounds, error) {
	roundRows, err := q.ListRounds(ctx, id)
	if err != nil {
		return storedRounds{}, err
	}
	bidRows, err := q.ListBids(ctx, id)
	if err != nil {
		return storedRounds{}, err
	}
	scoreRows, err := q.ListRoundScores(ctx, id)
	if err != nil {
		return storedRounds{}, err
	}

	rounds := storedRounds{stored: len(roundRows)}
	for i, r := range roundRows {
		number := int(r.Number)
		if number != i+1 {
			return storedRounds{}, fmt.Errorf("round %d is stored where round %d should be", number, i+1)
		}
		// Both lists are in round order, so each round's rows come first.
		var bids []db.ListBidsRow
		for len(bidRows) > 0 && int(bidRows[0].Round) == number {
			bids, bidRows = append(bids, bidRows[0]), bidRows[1:]
		}
		var scores []db.ListRoundScoresRow
		for len(scoreRows) > 0 && int(scoreRows[0].Round) == number {
			scores, scoreRows = append(scores, scoreRows[0]), scoreRows[1:]
		}

		if len(scores) == 0 {
			if i != len(roundRows)-1 {
				return storedRounds{}, fmt.Errorf("round %d has no scores but is not the last round", number)
			}
			rounds.current = &storedRound{number: number, dealer: engine.Seat(r.Dealer), trump: r.Trump, bids: bids}
			break
		}
		if len(scores) != engine.Seats {
			return storedRounds{}, fmt.Errorf("round %d has scores for %d seats", number, len(scores))
		}
		result := engine.RoundResult{Dealer: engine.Seat(r.Dealer)}
		if result.Bids, err = bidsBySeat(number, bids); err != nil {
			return storedRounds{}, err
		}
		if !r.Trump.Valid {
			return storedRounds{}, fmt.Errorf("round %d has scores but no trump", number)
		}
		if result.Trump, err = trumpOf(r.Trump.Trump); err != nil {
			return storedRounds{}, err
		}
		for _, s := range scores {
			result.Tricks[s.Seat] = int(s.TricksWon)
			result.Scores[s.Seat] = int(s.Score)
		}
		rounds.completed = append(rounds.completed, result)
	}
	return rounds, nil
}

// bidsBySeat returns a round's complete bidding, indexed by seat.
func bidsBySeat(round int, bids []db.ListBidsRow) ([engine.Seats]int, error) {
	var bySeat [engine.Seats]int
	if len(bids) != engine.Seats {
		return bySeat, fmt.Errorf("round %d has %d bids where its bidding should be complete", round, len(bids))
	}
	for _, b := range bids {
		bySeat[b.Seat] = int(b.Tricks)
	}
	return bySeat, nil
}

// loadRound returns the state of a game whose round is under way.
func loadRound(ctx context.Context, q *db.Queries, row db.GetGameRow, game engine.Game, r storedRound) (engine.State, error) {
	hands, err := engine.Deal(game.Seed, r.number)
	if err != nil {
		return nil, err
	}
	round := engine.Round{Number: r.number, Dealer: r.dealer, Hands: hands}

	if row.Phase == db.GamePhaseBidding {
		if r.trump.Valid || len(r.bids) >= engine.Seats {
			return nil, fmt.Errorf("round %d is stored as being bid, with %d bids and trump set: %t", r.number, len(r.bids), r.trump.Valid)
		}
		var bids []int
		for i, b := range r.bids {
			if int(b.Position) != i {
				return nil, fmt.Errorf("round %d has a bid at position %d where position %d should be", r.number, b.Position, i)
			}
			bids = append(bids, int(b.Tricks))
		}
		return engine.Bidding{Game: game, Round: round, Bids: bids}, nil
	}

	bids, err := bidsBySeat(r.number, r.bids)
	if err != nil {
		return nil, err
	}
	if row.Phase == db.GamePhaseTrumpSelection {
		if r.trump.Valid {
			return nil, fmt.Errorf("round %d is stored as awaiting its trump but has one", r.number)
		}
		return engine.TrumpSelection{Game: game, Round: round, Bids: bids}, nil
	}

	if !r.trump.Valid {
		return nil, fmt.Errorf("round %d is stored as being played but has no trump", r.number)
	}
	trump, err := trumpOf(r.trump.Trump)
	if err != nil {
		return nil, err
	}
	playing := engine.Playing{Game: game, Round: round, Bids: bids, Trump: trump}
	if err := loadTricks(ctx, q, row.ID, &playing); err != nil {
		return nil, err
	}
	return playing, nil
}

// loadTricks fills in the tricks of a round being played: those completed,
// the one in play, and the hands with every card played taken out.
func loadTricks(ctx context.Context, q *db.Queries, id int64, playing *engine.Playing) error {
	round := int16(playing.Number)
	trickRows, err := q.ListTricks(ctx, db.ListTricksParams{GameID: id, Round: round})
	if err != nil {
		return err
	}
	playRows, err := q.ListPlays(ctx, db.ListPlaysParams{GameID: id, Round: round})
	if err != nil {
		return err
	}
	if len(trickRows) == 0 {
		return fmt.Errorf("round %d is being played but has no trick", playing.Number)
	}

	for i, t := range trickRows {
		if int(t.Number) != i+1 {
			return fmt.Errorf("trick %d of round %d is stored where trick %d should be", t.Number, playing.Number, i+1)
		}
		// The plays are in trick order, so this trick's come first.
		var plays []db.ListPlaysRow
		for len(playRows) > 0 && playRows[0].Trick == t.Number {
			plays, playRows = append(plays, playRows[0]), playRows[1:]
		}
		cards := make([]engine.Card, len(plays))
		for j, p := range plays {
			if int(p.Position) != j {
				return fmt.Errorf("trick %d of round %d has a card at position %d where position %d should be", t.Number, playing.Number, p.Position, j)
			}
			if cards[j], err = engine.ParseCard(p.Card); err != nil {
				return fmt.Errorf("trick %d of round %d: %w", t.Number, playing.Number, err)
			}
			hand := playing.Hands[p.Seat]
			held := slices.Index(hand, cards[j])
			if held < 0 {
				return fmt.Errorf("trick %d of round %d: seat %d played %v, which it was not dealt or had already played", t.Number, playing.Number, p.Seat, cards[j])
			}
			playing.Hands[p.Seat] = slices.Delete(slices.Clone(hand), held, held+1)
		}

		last := i == len(trickRows)-1
		switch {
		case last && !t.Winner.Valid && len(plays) < engine.Seats:
			playing.Leader = engine.Seat(t.Leader)
			if len(cards) > 0 {
				playing.Plays = cards
			}
		case !last && t.Winner.Valid && len(plays) == engine.Seats:
			trick := engine.Trick{Leader: engine.Seat(t.Leader), Winner: engine.Seat(t.Winner.Int16)}
			for j, p := range plays {
				trick.Cards[p.Seat] = cards[j]
			}
			playing.Tricks = append(playing.Tricks, trick)
		default:
			return fmt.Errorf("trick %d of round %d has %d cards, a winner set: %t, and is the last stored: %t", t.Number, playing.Number, len(plays), t.Winner.Valid, last)
		}
	}
	return nil
}

// loadFinalTrick returns the last trick of a round that has been scored.
func loadFinalTrick(ctx context.Context, q *db.Queries, id int64, round int) (*engine.Trick, error) {
	rows, err := q.ListFinalTrickPlays(ctx, db.ListFinalTrickPlaysParams{GameID: id, Round: int16(round)})
	if err != nil {
		return nil, err
	}
	if len(rows) != engine.Seats {
		return nil, fmt.Errorf("round %d has scores but its last trick has %d cards", round, len(rows))
	}
	first := rows[0]
	if !first.Winner.Valid {
		return nil, fmt.Errorf("round %d has scores but trick %d has no winner", round, first.Number)
	}
	trick := engine.Trick{Leader: engine.Seat(first.Leader), Winner: engine.Seat(first.Winner.Int16)}
	for i, r := range rows {
		if int(r.Position) != i {
			return nil, fmt.Errorf("trick %d of round %d has a card at position %d where position %d should be", r.Number, round, r.Position, i)
		}
		if trick.Cards[r.Seat], err = engine.ParseCard(r.Card); err != nil {
			return nil, fmt.Errorf("trick %d of round %d: %w", r.Number, round, err)
		}
	}
	return &trick, nil
}
