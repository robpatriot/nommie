package storage

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// playerColumn stores a player id, with null for the zero id, which is not a
// player.
func playerColumn(player engine.PlayerID) pgtype.Int8 {
	return pgtype.Int8{Int64: int64(player), Valid: player != 0}
}

func phaseColumn(phase engine.Phase) (db.GamePhase, error) {
	switch phase {
	case engine.PhasePregame:
		return db.GamePhasePregame, nil
	case engine.PhaseBidding:
		return db.GamePhaseBidding, nil
	case engine.PhaseTrumpSelection:
		return db.GamePhaseTrumpSelection, nil
	case engine.PhasePlaying:
		return db.GamePhasePlaying, nil
	case engine.PhaseFinished:
		return db.GamePhaseFinished, nil
	case engine.PhaseAbandoned:
		return db.GamePhaseAbandoned, nil
	}
	return "", fmt.Errorf("phase %d is not a phase", phase)
}

func trumpColumn(trump engine.Trump) (db.Trump, error) {
	switch trump {
	case engine.TrumpClubs:
		return db.TrumpClubs, nil
	case engine.TrumpDiamonds:
		return db.TrumpDiamonds, nil
	case engine.TrumpHearts:
		return db.TrumpHearts, nil
	case engine.TrumpSpades:
		return db.TrumpSpades, nil
	case engine.NoTrumps:
		return db.TrumpNoTrumps, nil
	}
	return "", fmt.Errorf("trump %d is not a choice of trump", trump)
}

func trumpOf(column db.Trump) (engine.Trump, error) {
	switch column {
	case db.TrumpClubs:
		return engine.TrumpClubs, nil
	case db.TrumpDiamonds:
		return engine.TrumpDiamonds, nil
	case db.TrumpHearts:
		return engine.TrumpHearts, nil
	case db.TrumpSpades:
		return engine.TrumpSpades, nil
	case db.TrumpNoTrumps:
		return engine.NoTrumps, nil
	}
	return 0, fmt.Errorf("stored trump %q is not a choice of trump", column)
}

// seatRow returns the row for a seat's occupant.
func seatRow(game GameID, seat int, occupant engine.Occupant, ready bool) db.InsertSeatParams {
	row := db.InsertSeatParams{GameID: int64(game), Seat: int16(seat), Ready: ready}
	human := func(h engine.Human) {
		row.UserID = playerColumn(h.Player)
		row.Joined = pgtype.Int4{Int32: int32(h.Joined), Valid: h.Player != 0}
	}
	switch o := occupant.(type) {
	case engine.Human:
		row.Kind = db.OccupantKindHuman
		human(o)
	case engine.AI:
		row.Kind = db.OccupantKindAi
		row.AiPersonality = pgtype.Text{String: o.Personality, Valid: true}
		row.AiDifficulty = pgtype.Text{String: o.Difficulty, Valid: true}
		// Set only when the AI is playing for a human who left.
		human(o.Original)
	}
	return row
}

// occupantOf returns the occupant a seat's row describes. The table's checks
// already make the columns agree with the kind.
func occupantOf(row db.ListSeatsRow) (engine.Occupant, error) {
	human := engine.Human{Player: engine.PlayerID(row.UserID.Int64), Joined: int(row.Joined.Int32)}
	switch row.Kind {
	case db.OccupantKindHuman:
		return human, nil
	case db.OccupantKindAi:
		return engine.AI{
			Personality: row.AiPersonality.String,
			Difficulty:  row.AiDifficulty.String,
			Original:    human,
		}, nil
	}
	return nil, fmt.Errorf("seat %d: stored kind %q is not a kind of occupant", row.Seat, row.Kind)
}

// started returns the part every phase of a started game carries, or false
// for an unstarted game.
func started(state engine.State) (engine.Game, bool) {
	switch s := state.(type) {
	case engine.Bidding:
		return s.Game, true
	case engine.TrumpSelection:
		return s.Game, true
	case engine.Playing:
		return s.Game, true
	case engine.Finished:
		return s.Game, true
	case engine.Abandoned:
		return s.Game, true
	case engine.Pregame:
	}
	return engine.Game{}, false
}
