package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// ListedGame is a game as the lobby lists it: who is at its table, and not
// how play stands.
type ListedGame struct {
	ID      GameID
	Name    string
	Started bool
	// Created is when the game was created, which never changes.
	Created time.Time
	// Host is zero when nobody holds the host's powers.
	Host engine.PlayerID
	// Seats holds who sits where. An AI seat's version is not read: the
	// lobby does not show it.
	Seats [engine.Seats]engine.Occupant
	// Names holds the display name of everyone the seats name.
	Names map[engine.PlayerID]string
}

// LobbyGames returns every game not yet started and every game in
// progress, newest first. It is one statement, so it sees one moment of the
// database.
func LobbyGames(ctx context.Context, conn Conn) ([]ListedGame, error) {
	rows, err := db.New(conn).ListLobbyGames(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the games for the lobby: %w", err)
	}
	var games []ListedGame
	for _, row := range rows {
		// The rows of one game are together, as the query orders them.
		if len(games) == 0 || games[len(games)-1].ID != GameID(row.ID) {
			games = append(games, ListedGame{
				ID:      GameID(row.ID),
				Name:    row.Name,
				Started: row.Phase != db.GamePhasePregame,
				Created: row.CreatedAt.Time,
				Host:    engine.PlayerID(row.HostID.Int64),
				Names:   map[engine.PlayerID]string{},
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
			return nil, fmt.Errorf("listing the games for the lobby: game %d: %w", row.ID, err)
		}
	}
	return games, nil
}

// LiveGames returns how many games not yet started or in progress hold a
// seat of the user's: one they play, or one an AI player plays since they
// left. It returns ErrNoUser if there is no such user.
//
// It locks the user until the transaction ends, so that of two transactions
// that count before adding a seat, the second counts the first one's. A
// transaction that also locks a game locks the game first, so that no two can
// wait on each other.
func LiveGames(ctx context.Context, tx pgx.Tx, user engine.PlayerID) (int, error) {
	// Two statements, not one: each sees what had committed when it began,
	// so only a count that begins once the lock is held sees what the
	// lock's last holder wrote.
	_, err := db.New(tx).LockUser(ctx, int64(user))
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoUser
	}
	if err != nil {
		return 0, fmt.Errorf("locking user %d: %w", user, err)
	}
	count, err := db.New(tx).CountLiveGames(ctx, pgtype.Int8{Int64: int64(user), Valid: true})
	if err != nil {
		return 0, fmt.Errorf("counting the live games of user %d: %w", user, err)
	}
	return int(count), nil
}

// seatListed puts the occupant a seat's row describes in its seat, and the
// name of the person it names, if any, in names.
func seatListed(seats *[engine.Seats]engine.Occupant, names map[engine.PlayerID]string, row db.ListSeatsRow, name pgtype.Text) error {
	occupant, err := occupantOf(row)
	if err != nil {
		return err
	}
	seats[row.Seat] = occupant
	if row.UserID.Valid {
		names[engine.PlayerID(row.UserID.Int64)] = name.String
	}
	return nil
}
