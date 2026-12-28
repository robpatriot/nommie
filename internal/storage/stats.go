package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// PlayedGame is a finished game as the stats need it: who sat where at the
// end, and what happened in each round.
type PlayedGame struct {
	ID    GameID
	Ended time.Time
	Seats [engine.Seats]engine.Occupant
	// Names holds the display name of everyone the seats name.
	Names map[engine.PlayerID]string
	// Rounds holds every round of the game, in order.
	Rounds []PlayedRound
}

// PlayedRound is a completed round and who made its moves.
type PlayedRound struct {
	engine.RoundResult
	// TrumpSeat is the seat that chose the trump.
	TrumpSeat engine.Seat
	// StoodIn says whether a stand-in made any of the seat's moves: its bid,
	// its choice of trump or a card.
	StoodIn [engine.Seats]bool
}

// PlayedGames returns every finished game, the first to end first, then by
// id. It reads in several queries, so the transaction must give them all one
// moment of the database.
func PlayedGames(ctx context.Context, tx pgx.Tx) ([]PlayedGame, error) {
	q := db.New(tx)
	games, err := playedSeats(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("reading the seats of the finished games: %w", err)
	}
	byID := make(map[int64]*PlayedGame, len(games))
	for i := range games {
		byID[int64(games[i].ID)] = &games[i]
	}
	if err := playedRounds(ctx, q, byID); err != nil {
		return nil, fmt.Errorf("reading the rounds of the finished games: %w", err)
	}
	if err := playedSeatRounds(ctx, q, byID); err != nil {
		return nil, fmt.Errorf("reading the bids and scores of the finished games: %w", err)
	}

	plays, err := q.ListStandInPlays(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the stand-ins' cards: %w", err)
	}
	for _, row := range plays {
		round, err := playedRound(byID, row.GameID, row.Round)
		if err != nil {
			return nil, fmt.Errorf("reading the stand-ins' cards: %w", err)
		}
		round.StoodIn[row.Seat] = true
	}
	return games, nil
}

// playedSeats returns the finished games with their seats and no rounds.
func playedSeats(ctx context.Context, q *db.Queries) ([]PlayedGame, error) {
	rows, err := q.ListPlayedSeats(ctx)
	if err != nil {
		return nil, err
	}
	games := make([]PlayedGame, 0, len(rows)/engine.Seats)
	for _, row := range rows {
		// The rows of one game are together, as the query orders them.
		if len(games) == 0 || games[len(games)-1].ID != GameID(row.ID) {
			games = append(games, PlayedGame{
				ID:     GameID(row.ID),
				Ended:  row.EndedAt.Time,
				Names:  map[engine.PlayerID]string{},
				Rounds: make([]PlayedRound, 0, engine.Rounds),
			})
		}
		game := &games[len(games)-1]
		err := seatListed(&game.Seats, game.Names, db.ListSeatsRow{
			Seat:           row.Seat,
			Kind:           row.Kind,
			UserID:         row.UserID,
			Joined:         row.Joined,
			AiPersonality:  row.AiPersonality,
			AiDifficulty:   row.AiDifficulty,
			AiVersionMajor: row.AiVersionMajor,
			AiVersionMinor: row.AiVersionMinor,
			AiName:         row.AiName,
		}, row.DisplayName)
		if err != nil {
			return nil, fmt.Errorf("game %d: %w", row.ID, err)
		}
	}
	for _, game := range games {
		for seat, occupant := range game.Seats {
			if occupant == nil {
				return nil, fmt.Errorf("game %d has no occupant for seat %d", game.ID, seat)
			}
		}
	}
	return games, nil
}

// playedRounds adds each game's rounds, still without what the seats did.
func playedRounds(ctx context.Context, q *db.Queries, games map[int64]*PlayedGame) error {
	rows, err := q.ListPlayedRounds(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		game, ok := games[row.GameID]
		if !ok {
			return fmt.Errorf("game %d has rounds and no seats", row.GameID)
		}
		if int(row.Number) != len(game.Rounds)+1 {
			return fmt.Errorf("game %d: round %d follows %d rounds", row.GameID, row.Number, len(game.Rounds))
		}
		// The table's checks make the three columns whole together.
		if !row.Trump.Valid {
			return fmt.Errorf("game %d: round %d has no trump", row.GameID, row.Number)
		}
		trump, err := trumpOf(row.Trump.Trump)
		if err != nil {
			return fmt.Errorf("game %d: round %d: %w", row.GameID, row.Number, err)
		}
		round := PlayedRound{
			RoundResult: engine.RoundResult{Dealer: engine.Seat(row.Dealer), Trump: trump},
			TrumpSeat:   engine.Seat(row.TrumpSeat.Int16),
		}
		round.StoodIn[round.TrumpSeat] = row.TrumpStandIn.Bool
		game.Rounds = append(game.Rounds, round)
	}
	for id, game := range games {
		if len(game.Rounds) != engine.Rounds {
			return fmt.Errorf("game %d is finished with %d rounds", id, len(game.Rounds))
		}
	}
	return nil
}

// playedSeatRounds adds what each seat bid, won and scored in each round.
func playedSeatRounds(ctx context.Context, q *db.Queries, games map[int64]*PlayedGame) error {
	rows, err := q.ListPlayedSeatRounds(ctx)
	if err != nil {
		return err
	}
	// The tables hold a seat's round once at most, so the count shows that
	// none is missing.
	if want := len(games) * engine.Rounds * engine.Seats; len(rows) != want {
		return fmt.Errorf("%d finished games have %d bids with scores, want %d", len(games), len(rows), want)
	}
	for _, row := range rows {
		round, err := playedRound(games, row.GameID, row.Round)
		if err != nil {
			return err
		}
		round.Bids[row.Seat] = int(row.Tricks)
		round.Tricks[row.Seat] = int(row.TricksWon)
		round.Scores[row.Seat] = int(row.Score)
		if row.StandIn {
			round.StoodIn[row.Seat] = true
		}
	}
	return nil
}

// playedRound returns the round of the game that a row names.
func playedRound(games map[int64]*PlayedGame, id int64, number int16) (*PlayedRound, error) {
	game, ok := games[id]
	if !ok || number < 1 || int(number) > len(game.Rounds) {
		return nil, fmt.Errorf("game %d has no round %d", id, number)
	}
	return &game.Rounds[number-1], nil
}
