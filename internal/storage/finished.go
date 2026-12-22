package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// FinishedGame is a finished game as the lists of finished games show it:
// who sat where at the end, and the result.
type FinishedGame struct {
	ID    GameID
	Name  string
	Ended time.Time
	// Seats holds who sat where. An AI seat's version is not read: the lists
	// do not show it.
	Seats [engine.Seats]engine.Occupant
	// Names holds the display name of everyone the seats name.
	Names map[engine.PlayerID]string
	// Scores holds each seat's final total, and Won whether it won, as the
	// engine stated them when the game finished.
	Scores [engine.Seats]int
	Won    [engine.Seats]bool
}

// FinishedAfter marks where a page of finished games ended: the last game
// on it. The next page holds the games listed after that one.
type FinishedAfter struct {
	Ended time.Time
	ID    GameID
}

// FinishedGames returns up to limit of the finished games the user holds a
// seat in, those they left part-way included, newest first: by the end, then
// by id. With after, the list continues after that game; with nil, it starts
// from the newest. It is one statement, so it sees one moment of the
// database.
func FinishedGames(ctx context.Context, conn Conn, user engine.PlayerID, after *FinishedAfter, limit int) ([]FinishedGame, error) {
	params := db.ListFinishedGamesParams{UserID: playerColumn(user), PageSize: int32(limit)}
	if after != nil {
		params.AfterID = pgtype.Int8{Int64: int64(after.ID), Valid: true}
		params.AfterEnded = pgtype.Timestamptz{Time: after.Ended, Valid: true}
	}
	rows, err := db.New(conn).ListFinishedGames(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("listing the finished games of user %d: %w", user, err)
	}
	var games []FinishedGame
	for _, row := range rows {
		// The rows of one game are together, as the query orders them.
		if len(games) == 0 || games[len(games)-1].ID != GameID(row.ID) {
			games = append(games, FinishedGame{
				ID:    GameID(row.ID),
				Name:  row.Name,
				Ended: row.EndedAt.Time,
				Names: map[engine.PlayerID]string{},
			})
		}
		game := &games[len(games)-1]
		err := seatListed(&game.Seats, game.Names, db.ListSeatsRow{
			Seat:          row.Seat,
			Kind:          row.Kind,
			UserID:        row.UserID,
			Joined:        row.Joined,
			AiPersonality: row.AiPersonality,
			AiDifficulty:  row.AiDifficulty,
			AiName:        row.AiName,
		}, row.DisplayName)
		if err != nil {
			return nil, fmt.Errorf("listing the finished games of user %d: game %d: %w", user, row.ID, err)
		}
		game.Scores[row.Seat] = int(row.Score)
		game.Won[row.Seat] = row.Won
	}
	for _, game := range games {
		for seat, occupant := range game.Seats {
			if occupant == nil {
				return nil, fmt.Errorf("listing the finished games of user %d: game %d has no occupant or no result for seat %d", user, game.ID, seat)
			}
		}
	}
	return games, nil
}
