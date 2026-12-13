package storage

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// Save stores one change to a game: the state the engine returned and the
// events it returned with it. game is the game as loaded, before the change.
// It returns the game after the change, one version on.
//
// The events say what to write. For the rows of play (rounds, bids, tricks,
// plays and scores) an event says what happened, such as who bid what or
// which card was played, and the states say where it belongs when the event
// does not: which round, which trick and which position. The game's own row
// and its seats are written whole from the new state, whichever events call
// for it, and the seats are marked with whom the engine says the game now
// waits on. Nothing is worked out here.
//
// at is the instant of the change. A wait that begins with it is recorded as
// beginning then, and that time orders the lists of waiting games. A game
// that ends with it is recorded as ending then, which orders the lists of
// finished games.
func Save(ctx context.Context, tx pgx.Tx, game Game, after engine.State, events []engine.Event, at time.Time) (Game, error) {
	w := writer{q: db.New(tx), id: game.ID, before: game.State, after: after, at: at}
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
	// Most moves leave the game waiting on whom it was, and the seats' rows
	// then already say so.
	if waiting := engine.WaitingOn(after); w.seatsChanged || !slices.Equal(waiting, engine.WaitingOn(game.State)) {
		if err := writeWaiting(ctx, w.q, game.ID, waiting, at); err != nil {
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
	at            time.Time
	// seatsChanged is set by any event that changes who is at the table or
	// who is ready. The seats are then written afresh from the new state.
	seatsChanged bool
}

func (w *writer) write(ctx context.Context, event engine.Event) error {
	switch e := event.(type) {
	case engine.PlayerJoined, engine.PlayerLeft, engine.PlayerReturned,
		engine.AIAdded, engine.AIChanged, engine.AIRemoved, engine.ReadyChanged:
		w.seatsChanged = true

	case engine.HostChanged, engine.GameAbandoned:
		// Held on the game's own row, which every save writes.

	case engine.GameFinished:
		// The phase is held on the game's own row; the result is the
		// engine's, stored as it states it.
		won := [engine.Seats]bool{}
		for _, seat := range e.Winners {
			won[seat] = true
		}
		for seat := range engine.Seats {
			err := w.q.InsertGameResult(ctx, db.InsertGameResultParams{
				GameID: int64(w.id),
				Seat:   int16(seat),
				Score:  int16(e.Totals[seat]),
				Won:    won[seat],
			})
			if err != nil {
				return err
			}
		}

	case engine.GameStarted:
		// Starting clears the ready flags.
		w.seatsChanged = true

	case engine.RoundStarted:
		if bidding, ok := w.after.(engine.Bidding); !ok || bidding.Number != e.Number {
			return fmt.Errorf("round %d started, but the game is not bidding in it", e.Number)
		}
		return w.q.InsertRound(ctx, db.InsertRoundParams{
			GameID: int64(w.id),
			Number: int16(e.Number),
			Dealer: int16(e.Dealer),
		})

	case engine.BidMade:
		bidding, ok := w.before.(engine.Bidding)
		if !ok {
			return fmt.Errorf("a bid was made in phase %d", w.before.Phase())
		}
		err := w.q.InsertBid(ctx, db.InsertBidParams{
			GameID:   int64(w.id),
			Round:    int16(bidding.Number),
			Position: int16(len(bidding.Bids)),
			Seat:     int16(e.Seat),
			Tricks:   int16(e.Tricks),
		})
		if err != nil || !w.standIn(e.Seat) {
			return err
		}
		return w.q.InsertStandInBid(ctx, db.InsertStandInBidParams{
			GameID: int64(w.id),
			Round:  int16(bidding.Number),
			Seat:   int16(e.Seat),
		})

	case engine.TrumpChosen:
		return w.writeTrump(ctx, e)

	case engine.CardPlayed:
		playing, ok := w.before.(engine.Playing)
		if !ok {
			return fmt.Errorf("a card was played in phase %d", w.before.Phase())
		}
		trick := int16(len(playing.Tricks) + 1)
		err := w.q.InsertPlay(ctx, db.InsertPlayParams{
			GameID:   int64(w.id),
			Round:    int16(playing.Number),
			Trick:    trick,
			Position: int16(len(playing.Plays)),
			Seat:     int16(e.Seat),
			Card:     e.Card.String(),
		})
		if err != nil || !w.standIn(e.Seat) {
			return err
		}
		return w.q.InsertStandInPlay(ctx, db.InsertStandInPlayParams{
			GameID: int64(w.id),
			Round:  int16(playing.Number),
			Trick:  trick,
			Seat:   int16(e.Seat),
		})

	case engine.TrickStarted:
		playing, ok := w.after.(engine.Playing)
		if !ok {
			return fmt.Errorf("a trick started into phase %d, not playing", w.after.Phase())
		}
		return w.q.InsertTrick(ctx, db.InsertTrickParams{
			GameID: int64(w.id),
			Round:  int16(playing.Number),
			Number: int16(len(playing.Tricks) + 1),
			Leader: int16(e.Leader),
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
	}
	return nil
}

// writeTrump stores the round's trump.
func (w *writer) writeTrump(ctx context.Context, e engine.TrumpChosen) error {
	selection, ok := w.before.(engine.TrumpSelection)
	if !ok {
		return fmt.Errorf("trump was chosen in phase %d", w.before.Phase())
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
	if !w.standIn(e.Seat) {
		return nil
	}
	return w.q.InsertStandInTrump(ctx, db.InsertStandInTrumpParams{
		GameID: int64(w.id),
		Round:  int16(selection.Number),
		Seat:   int16(e.Seat),
	})
}

// standIn reports whether seat was held, before the change, by an AI playing
// for a human who had left. A leave and a move are separate changes, so the
// seating before a move is the seating at the move.
func (w *writer) standIn(seat engine.Seat) bool {
	game, ok := started(w.before)
	if !ok {
		return false
	}
	ai, ok := game.Seats[seat].(engine.AI)
	return ok && ai.Original.Player != 0
}

// writeTrickWon stores the winner of the trick just completed.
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
		Winner: pgtype.Int2{Int16: int16(e.Winner), Valid: true},
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("trick %d of round %d is not stored as in play", number, playing.Number)
	}
	return nil
}

// writeGame writes the game's own row and moves it on one version. The update
// also matches the version the game was loaded at. Under the row lock it
// cannot miss; if it does, the caller did not hold the lock.
func (w *writer) writeGame(ctx context.Context, version int64) error {
	phase, err := phaseColumn(w.after.Phase())
	if err != nil {
		return err
	}
	update := db.UpdateGameParams{ID: int64(w.id), Version: version, Phase: phase}
	if pregame, ok := w.after.(engine.Pregame); ok {
		update.HostID = playerColumn(pregame.Host)
	} else if game, ok := started(w.after); ok {
		update.HostID = playerColumn(game.Host)
	}
	wasPregame := w.before.Phase() == engine.PhasePregame
	update.Started = wasPregame && w.after.Phase() != engine.PhasePregame
	update.Ended = !over(w.before) && over(w.after)
	update.At = pgtype.Timestamptz{Time: w.at, Valid: true}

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
	if pregame, ok := state.(engine.Pregame); ok {
		seats, ready = pregame.Seats, pregame.Ready
	} else if game, ok := started(state); ok {
		seats = game.Seats
	}
	old, err := q.DeleteSeats(ctx, int64(id))
	if err != nil {
		return err
	}
	// A human the game was waiting on keeps the time the wait began, which
	// would otherwise go with the row. writeWaiting then says who it waits
	// on now.
	since := map[int64]pgtype.Timestamptz{}
	for _, row := range old {
		if row.UserID.Valid {
			since[row.UserID.Int64] = row.WaitingSince
		}
	}
	for seat, occupant := range seats {
		if occupant == nil {
			continue
		}
		row := seatRow(id, seat, occupant, ready[seat])
		if human, ok := occupant.(engine.Human); ok {
			row.WaitingSince = since[int64(human.Player)]
		}
		if err := q.InsertSeat(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

// writeWaiting marks the game as waiting on the people given, who are the
// engine's answer, and on nobody else. A wait that begins is recorded as
// beginning at the instant given.
func writeWaiting(ctx context.Context, q *db.Queries, id GameID, waiting []engine.PlayerID, at time.Time) error {
	users := make([]int64, len(waiting))
	for i, player := range waiting {
		users[i] = int64(player)
	}
	return q.SetWaiting(ctx, db.SetWaitingParams{
		GameID: int64(id),
		Users:  users,
		Since:  pgtype.Timestamptz{Time: at, Valid: true},
	})
}
