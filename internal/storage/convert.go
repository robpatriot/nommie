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

func phaseOf(column db.GamePhase) (engine.Phase, error) {
	switch column {
	case db.GamePhasePregame:
		return engine.PhasePregame, nil
	case db.GamePhaseBidding:
		return engine.PhaseBidding, nil
	case db.GamePhaseTrumpSelection:
		return engine.PhaseTrumpSelection, nil
	case db.GamePhasePlaying:
		return engine.PhasePlaying, nil
	case db.GamePhaseFinished:
		return engine.PhaseFinished, nil
	case db.GamePhaseAbandoned:
		return engine.PhaseAbandoned, nil
	}
	return 0, fmt.Errorf("phase %q is not a phase", column)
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
		row.AiVersionMajor = pgtype.Int2{Int16: int16(o.Version.Major), Valid: true}
		row.AiVersionMinor = pgtype.Int2{Int16: int16(o.Version.Minor), Valid: true}
		row.AiName = pgtype.Text{String: o.Name, Valid: true}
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
			Version: engine.AIVersion{
				Major: int(row.AiVersionMajor.Int16),
				Minor: int(row.AiVersionMinor.Int16),
			},
			Name:     row.AiName.String,
			Original: human,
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

func colourSchemeColumn(scheme ColourScheme) (db.ColourScheme, error) {
	switch scheme {
	case ColourSchemeSystem:
		return db.ColourSchemeSystem, nil
	case ColourSchemeLight:
		return db.ColourSchemeLight, nil
	case ColourSchemeDark:
		return db.ColourSchemeDark, nil
	}
	return "", fmt.Errorf("%d is not a colour scheme", scheme)
}

func colourSchemeOf(column db.ColourScheme) (ColourScheme, error) {
	switch column {
	case db.ColourSchemeSystem:
		return ColourSchemeSystem, nil
	case db.ColourSchemeLight:
		return ColourSchemeLight, nil
	case db.ColourSchemeDark:
		return ColourSchemeDark, nil
	}
	return 0, fmt.Errorf("stored colour scheme %q is not one", column)
}

func themeColumn(theme Theme) (db.Theme, error) {
	switch theme {
	case ThemeStandard:
		return db.ThemeStandard, nil
	case ThemeHighRoller:
		return db.ThemeHighRoller, nil
	case ThemeOldtime:
		return db.ThemeOldtime, nil
	}
	return "", fmt.Errorf("%d is not a theme", theme)
}

func themeOf(column db.Theme) (Theme, error) {
	switch column {
	case db.ThemeStandard:
		return ThemeStandard, nil
	case db.ThemeHighRoller:
		return ThemeHighRoller, nil
	case db.ThemeOldtime:
		return ThemeOldtime, nil
	}
	return 0, fmt.Errorf("stored theme %q is not one", column)
}

func localeColumn(locale Locale) (db.Locale, error) {
	switch locale {
	case LocaleBrowser:
		return db.LocaleBrowser, nil
	case LocaleEnGB:
		return db.LocaleEnGB, nil
	case LocaleFrFR:
		return db.LocaleFrFR, nil
	case LocaleDeDE:
		return db.LocaleDeDE, nil
	case LocaleEsES:
		return db.LocaleEsES, nil
	case LocaleItIT:
		return db.LocaleItIT, nil
	}
	return "", fmt.Errorf("%d is not a language", locale)
}

func localeOf(column db.Locale) (Locale, error) {
	switch column {
	case db.LocaleBrowser:
		return LocaleBrowser, nil
	case db.LocaleEnGB:
		return LocaleEnGB, nil
	case db.LocaleFrFR:
		return LocaleFrFR, nil
	case db.LocaleDeDE:
		return LocaleDeDE, nil
	case db.LocaleEsES:
		return LocaleEsES, nil
	case db.LocaleItIT:
		return LocaleItIT, nil
	}
	return 0, fmt.Errorf("stored language %q is not one", column)
}
