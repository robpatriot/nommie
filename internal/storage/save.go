package storage

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// Save stores one change to a game: the state the engine returned and the
// events it returned with it. game is the game as loaded, before the change.
// It returns the game after the change, one version on.
//
// Each event says what to write, and every value written is read from the
// engine's states; nothing is worked out here.
func Save(ctx context.Context, tx pgx.Tx, game Game, after engine.State, events []engine.Event) (Game, error) {
	w := writer{q: db.New(tx), id: game.ID, before: game.State, after: after}
	for _, event := range events {
		if err := w.write(ctx, event); err != nil {
			return Game{}, fmt.Errorf("saving game %d: %w", game.ID, err)
		}
	}
	if w.seatsChanged {
		if err := writeSeats(ctx, w.q, game.ID, after); err != nil {
			return Game{}, fmt.Errorf("saving game %d: %w", game.ID, err)
		}
	}
	if err := w.writeGame(ctx, game.Version); err != nil {
		return Game{}, fmt.Errorf("saving game %d: %w", game.ID, err)
	}
	game.Version++
	game.State = after
	return game, nil
}

type writer struct {
	q             *db.Queries
	id            GameID
	before, after engine.State
	// seatsChanged is set by any event that changes who is at the table or
	// who is ready. The seats are then written afresh from the new state.
	seatsChanged bool
}

func (w *writer) write(ctx context.Context, event engine.Event) error {
	switch e := event.(type) {
	case engine.PlayerJoined, engine.PlayerLeft, engine.PlayerReturned,
		engine.AIAdded, engine.AIChanged, engine.AIRemoved, engine.ReadyChanged:
		w.seatsChanged = true

	case engine.HostChanged, engine.GameFinished, engine.GameAbandoned:
		// Held on the game's own row, which every save writes.

	case engine.GameStarted:
		// Starting clears the ready flags.
		w.seatsChanged = true
		first, ok := w.after.(engine.Bidding)
		if !ok {
			return fmt.Errorf("the game started into phase %d, not bidding", w.after.Phase())
		}
		return w.insertRound(ctx, first.Round)

	case engine.BidMade:
		bidding, ok := w.before.(engine.Bidding)
		if !ok {
			return fmt.Errorf("a bid was made in phase %d", w.before.Phase())
		}
		return w.q.InsertBid(ctx, db.InsertBidParams{
			GameID:   int64(w.id),
			Round:    int16(bidding.Number),
			Position: int16(len(bidding.Bids)),
			Seat:     int16(e.Seat),
			Tricks:   int16(e.Tricks),
		})

	case engine.TrumpChosen:
		return w.writeTrump(ctx, e)

	case engine.CardPlayed:
		playing, ok := w.before.(engine.Playing)
		if !ok {
			return fmt.Errorf("a card was played in phase %d", w.before.Phase())
		}
		return w.q.InsertPlay(ctx, db.InsertPlayParams{
			GameID:   int64(w.id),
			Round:    int16(playing.Number),
			Trick:    int16(len(playing.Tricks) + 1),
			Position: int16(len(playing.Plays)),
			Seat:     int16(e.Seat),
			Card:     e.Card.String(),
		})

	case engine.TrickWon:
		return w.writeTrickWon(ctx, e)

	case engine.RoundScored:
		for seat := range engine.Seats {
			err := w.q.InsertRoundScore(ctx, db.InsertRoundScoreParams{
				GameID:    int64(w.id),
				Round:     int16(e.Number),
				Seat:      int16(seat),
				TricksWon: int16(e.Result.Tricks[seat]),
				Score:     int16(e.Result.Scores[seat]),
			})
			if err != nil {
				return err
			}
		}
		// The next round has begun unless that was the last.
		if next, ok := w.after.(engine.Bidding); ok {
			return w.insertRound(ctx, next.Round)
		}
	}
	return nil
}

func (w *writer) insertRound(ctx context.Context, round engine.Round) error {
	return w.q.InsertRound(ctx, db.InsertRoundParams{
		GameID: int64(w.id),
		Number: int16(round.Number),
		Dealer: int16(round.Dealer),
	})
}

// writeTrump stores the round's trump and opens its first trick, whose leader
// the engine has now named.
func (w *writer) writeTrump(ctx context.Context, e engine.TrumpChosen) error {
	selection, ok := w.before.(engine.TrumpSelection)
	if !ok {
		return fmt.Errorf("trump was chosen in phase %d", w.before.Phase())
	}
	playing, ok := w.after.(engine.Playing)
	if !ok {
		return fmt.Errorf("choosing trump led to phase %d, not playing", w.after.Phase())
	}
	trump, err := trumpColumn(e.Trump)
	if err != nil {
		return err
	}
	n, err := w.q.SetTrump(ctx, db.SetTrumpParams{
		GameID: int64(w.id),
		Number: int16(selection.Number),
		Trump:  db.NullTrump{Trump: trump, Valid: true},
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("round %d is not stored as awaiting its trump", selection.Number)
	}
	return w.insertTrick(ctx, playing)
}

// writeTrickWon stores the winner of the trick just completed and, if the
// round goes on, opens the next trick.
func (w *writer) writeTrickWon(ctx context.Context, e engine.TrickWon) error {
	playing, ok := w.before.(engine.Playing)
	if !ok {
		return fmt.Errorf("a trick was won in phase %d", w.before.Phase())
	}
	number := len(playing.Tricks) + 1
	n, err := w.q.SetTrickWinner(ctx, db.SetTrickWinnerParams{
		GameID: int64(w.id),
		Round:  int16(playing.Number),
		Number: int16(number),
		Winner: pgtype.Int2{Int16: int16(e.Trick.Winner), Valid: true},
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("trick %d of round %d is not stored as in play", number, playing.Number)
	}
	if next, ok := w.after.(engine.Playing); ok {
		return w.insertTrick(ctx, next)
	}
	return nil
}

// insertTrick opens the trick now being played, with the leader the engine
// has named.
func (w *writer) insertTrick(ctx context.Context, playing engine.Playing) error {
	return w.q.InsertTrick(ctx, db.InsertTrickParams{
		GameID: int64(w.id),
		Round:  int16(playing.Number),
		Number: int16(len(playing.Tricks) + 1),
		Leader: int16(playing.Leader),
	})
}

// writeGame writes the game's own row and moves it on one version. The update
// also matches the version the game was loaded at. Under the row lock it
// cannot miss; if it does, the caller did not hold the lock (D-17).
func (w *writer) writeGame(ctx context.Context, version int64) error {
	phase, err := phaseColumn(w.after.Phase())
	if err != nil {
		return err
	}
	update := db.UpdateGameParams{ID: int64(w.id), Version: version, Phase: phase}
	if lobby, ok := w.after.(engine.Lobby); ok {
		update.HostID = playerColumn(lobby.Host)
		update.Joins = pgtype.Int4{Int32: int32(lobby.Joins), Valid: true}
	} else if game, ok := started(w.after); ok {
		// A started game seats nobody new, so its count of joins stays.
		update.HostID = playerColumn(game.Host)
	}
	wasLobby := w.before.Phase() == engine.PhaseLobby
	update.Started = wasLobby && w.after.Phase() != engine.PhaseLobby
	update.Ended = !over(w.before) && over(w.after)

	n, err := w.q.UpdateGame(ctx, update)
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("the game is not at version %d: it was not locked, or no longer exists", version)
	}
	return nil
}

func over(state engine.State) bool {
	return state.Phase() == engine.PhaseFinished || state.Phase() == engine.PhaseAbandoned
}

// writeSeats replaces the game's seat rows with the seating of state.
func writeSeats(ctx context.Context, q *db.Queries, id GameID, state engine.State) error {
	var seats [engine.Seats]engine.Occupant
	var ready [engine.Seats]bool
	if lobby, ok := state.(engine.Lobby); ok {
		seats, ready = lobby.Seats, lobby.Ready
	} else if game, ok := started(state); ok {
		seats = game.Seats
	}
	if err := q.DeleteSeats(ctx, int64(id)); err != nil {
		return err
	}
	for seat, occupant := range seats {
		if occupant == nil {
			continue
		}
		if err := q.InsertSeat(ctx, seatRow(id, seat, occupant, ready[seat])); err != nil {
			return err
		}
	}
	return nil
}
