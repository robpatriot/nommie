package api

import (
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/storage"
)

// This file is the one place where the engine's values and the API's meet.
// Seats are numbered from 0 in the engine and from 1 in the API, so that an
// unset seat in a message can never be read as a real one.

func seatToWire(seat engine.Seat) nommiev1.Seat {
	return nommiev1.Seat(seat) + nommiev1.Seat_SEAT_1
}

// seatFromWire returns the engine's seat. The interceptor has refused a
// request whose seat is not one of the four.
func seatFromWire(seat nommiev1.Seat) engine.Seat {
	return engine.Seat(seat - nommiev1.Seat_SEAT_1)
}

func seatsToWire(seats []engine.Seat) []nommiev1.Seat {
	wire := make([]nommiev1.Seat, len(seats))
	for i, seat := range seats {
		wire[i] = seatToWire(seat)
	}
	return wire
}

// marked returns the seats that are set, in order.
func marked(seats [engine.Seats]bool) []nommiev1.Seat {
	var wire []nommiev1.Seat
	for seat, set := range seats {
		if set {
			wire = append(wire, seatToWire(engine.Seat(seat)))
		}
	}
	return wire
}

// bySeat returns four numbers in seat order.
func bySeat(numbers [engine.Seats]int) []int32 {
	wire := make([]int32, len(numbers))
	for i, n := range numbers {
		wire[i] = int32(n)
	}
	return wire
}

func suitToWire(suit engine.Suit) nommiev1.Suit {
	switch suit {
	case engine.Clubs:
		return nommiev1.Suit_SUIT_CLUBS
	case engine.Diamonds:
		return nommiev1.Suit_SUIT_DIAMONDS
	case engine.Hearts:
		return nommiev1.Suit_SUIT_HEARTS
	case engine.Spades:
		return nommiev1.Suit_SUIT_SPADES
	}
	return nommiev1.Suit_SUIT_UNSPECIFIED
}

func suitFromWire(suit nommiev1.Suit) engine.Suit {
	switch suit {
	case nommiev1.Suit_SUIT_CLUBS:
		return engine.Clubs
	case nommiev1.Suit_SUIT_DIAMONDS:
		return engine.Diamonds
	case nommiev1.Suit_SUIT_HEARTS:
		return engine.Hearts
	case nommiev1.Suit_SUIT_SPADES:
		return engine.Spades
	case nommiev1.Suit_SUIT_UNSPECIFIED:
	}
	return 0
}

// A rank's number is the same in both: the two of a suit is 2 and its ace
// is 14.
func cardToWire(card engine.Card) *nommiev1.Card {
	return &nommiev1.Card{Rank: nommiev1.Rank(card.Rank), Suit: suitToWire(card.Suit)}
}

func cardFromWire(card *nommiev1.Card) engine.Card {
	return engine.Card{Rank: engine.Rank(card.GetRank()), Suit: suitFromWire(card.GetSuit())}
}

func cardsToWire(cards []engine.Card) []*nommiev1.Card {
	wire := make([]*nommiev1.Card, len(cards))
	for i, card := range cards {
		wire[i] = cardToWire(card)
	}
	return wire
}

func trumpToWire(trump engine.Trump) nommiev1.Trump {
	switch trump {
	case engine.TrumpClubs:
		return nommiev1.Trump_TRUMP_CLUBS
	case engine.TrumpDiamonds:
		return nommiev1.Trump_TRUMP_DIAMONDS
	case engine.TrumpHearts:
		return nommiev1.Trump_TRUMP_HEARTS
	case engine.TrumpSpades:
		return nommiev1.Trump_TRUMP_SPADES
	case engine.NoTrumps:
		return nommiev1.Trump_TRUMP_NONE
	}
	return nommiev1.Trump_TRUMP_UNSPECIFIED
}

func trumpFromWire(trump nommiev1.Trump) engine.Trump {
	switch trump {
	case nommiev1.Trump_TRUMP_CLUBS:
		return engine.TrumpClubs
	case nommiev1.Trump_TRUMP_DIAMONDS:
		return engine.TrumpDiamonds
	case nommiev1.Trump_TRUMP_HEARTS:
		return engine.TrumpHearts
	case nommiev1.Trump_TRUMP_SPADES:
		return engine.TrumpSpades
	case nommiev1.Trump_TRUMP_NONE:
		return engine.NoTrumps
	case nommiev1.Trump_TRUMP_UNSPECIFIED:
	}
	return 0
}

func phaseToWire(phase engine.Phase) nommiev1.Phase {
	switch phase {
	case engine.PhasePregame:
		return nommiev1.Phase_PHASE_PREGAME
	case engine.PhaseBidding:
		return nommiev1.Phase_PHASE_BIDDING
	case engine.PhaseTrumpSelection:
		return nommiev1.Phase_PHASE_TRUMP_SELECTION
	case engine.PhasePlaying:
		return nommiev1.Phase_PHASE_PLAYING
	case engine.PhaseFinished:
		return nommiev1.Phase_PHASE_FINISHED
	}
	return nommiev1.Phase_PHASE_UNSPECIFIED
}

func bidReasonToWire(reason engine.BidReason) nommiev1.BidReason {
	switch reason {
	case engine.BidOutOfRange:
		return nommiev1.BidReason_BID_REASON_OUT_OF_RANGE
	case engine.BidZeroLimit:
		return nommiev1.BidReason_BID_REASON_ZERO_LIMIT
	case engine.BidDealerSum:
		return nommiev1.BidReason_BID_REASON_DEALER_SUM
	}
	return nommiev1.BidReason_BID_REASON_UNSPECIFIED
}

func joinOptionToWire(option engine.JoinOption) nommiev1.JoinOption {
	switch option {
	case engine.JoinNotOffered:
		return nommiev1.JoinOption_JOIN_OPTION_NOT_OFFERED
	case engine.JoinFreeSeat:
		return nommiev1.JoinOption_JOIN_OPTION_FREE_SEAT
	case engine.JoinAISeat:
		return nommiev1.JoinOption_JOIN_OPTION_AI_SEAT
	case engine.JoinFull:
		return nommiev1.JoinOption_JOIN_OPTION_FULL
	case engine.JoinClosed:
		// A game whose last human has left is deleted in the same
		// transaction, so no view of one is ever made.
	}
	return nommiev1.JoinOption_JOIN_OPTION_UNSPECIFIED
}

// The engine keeps an AI player's personality and difficulty as labels that
// the AI package owns. The API carries the personality as its label, and
// names each difficulty, of which there are three.

func difficultyFromWire(difficulty nommiev1.AiDifficulty) string {
	switch difficulty {
	case nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG:
		return ai.Strong
	case nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM:
		return ai.Medium
	case nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK:
		return ai.Weak
	case nommiev1.AiDifficulty_AI_DIFFICULTY_UNSPECIFIED:
	}
	return ""
}

func difficultyToWire(difficulty string) nommiev1.AiDifficulty {
	switch difficulty {
	case ai.Strong:
		return nommiev1.AiDifficulty_AI_DIFFICULTY_STRONG
	case ai.Medium:
		return nommiev1.AiDifficulty_AI_DIFFICULTY_MEDIUM
	case ai.Weak:
		return nommiev1.AiDifficulty_AI_DIFFICULTY_WEAK
	}
	return nommiev1.AiDifficulty_AI_DIFFICULTY_UNSPECIFIED
}

func aiFromWire(personality string, difficulty nommiev1.AiDifficulty) engine.AI {
	return engine.AI{Personality: personality, Difficulty: difficultyFromWire(difficulty)}
}

func accountToWire(account storage.Account) (*nommiev1.User, *nommiev1.Settings) {
	user := &nommiev1.User{
		Id:          int64(account.ID),
		DisplayName: account.DisplayName,
		Admin:       account.Admin,
	}
	settings := account.Settings
	return user, &nommiev1.Settings{
		ColourScheme:       colourSchemeToWire(settings.ColourScheme),
		Theme:              themeToWire(settings.Theme),
		Locale:             localeToWire(settings.Locale),
		ConfirmCardPlay:    settings.ConfirmCardPlay,
		PauseMs:            settings.PauseMs,
		PauseBetweenTricks: settings.PauseBetweenTricks,
		PauseAtRoundEnd:    settings.PauseAtRoundEnd,
	}
}

func colourSchemeToWire(scheme storage.ColourScheme) nommiev1.ColourScheme {
	switch scheme {
	case storage.ColourSchemeSystem:
		return nommiev1.ColourScheme_COLOUR_SCHEME_SYSTEM
	case storage.ColourSchemeLight:
		return nommiev1.ColourScheme_COLOUR_SCHEME_LIGHT
	case storage.ColourSchemeDark:
		return nommiev1.ColourScheme_COLOUR_SCHEME_DARK
	}
	return nommiev1.ColourScheme_COLOUR_SCHEME_UNSPECIFIED
}

// colourSchemeFromWire returns the stored colour scheme. The interceptor has
// refused a request whose scheme is unspecified or undefined.
func colourSchemeFromWire(scheme nommiev1.ColourScheme) storage.ColourScheme {
	switch scheme {
	case nommiev1.ColourScheme_COLOUR_SCHEME_SYSTEM:
		return storage.ColourSchemeSystem
	case nommiev1.ColourScheme_COLOUR_SCHEME_LIGHT:
		return storage.ColourSchemeLight
	case nommiev1.ColourScheme_COLOUR_SCHEME_DARK:
		return storage.ColourSchemeDark
	case nommiev1.ColourScheme_COLOUR_SCHEME_UNSPECIFIED:
	}
	return 0
}

func themeToWire(theme storage.Theme) nommiev1.Theme {
	switch theme {
	case storage.ThemeStandard:
		return nommiev1.Theme_THEME_STANDARD
	case storage.ThemeHighRoller:
		return nommiev1.Theme_THEME_HIGH_ROLLER
	case storage.ThemeOldtime:
		return nommiev1.Theme_THEME_OLDTIME
	}
	return nommiev1.Theme_THEME_UNSPECIFIED
}

// themeFromWire returns the stored theme. The interceptor has refused a
// request whose theme is unspecified or undefined.
func themeFromWire(theme nommiev1.Theme) storage.Theme {
	switch theme {
	case nommiev1.Theme_THEME_STANDARD:
		return storage.ThemeStandard
	case nommiev1.Theme_THEME_HIGH_ROLLER:
		return storage.ThemeHighRoller
	case nommiev1.Theme_THEME_OLDTIME:
		return storage.ThemeOldtime
	case nommiev1.Theme_THEME_UNSPECIFIED:
	}
	return 0
}

func localeToWire(locale storage.Locale) nommiev1.Locale {
	switch locale {
	case storage.LocaleBrowser:
		return nommiev1.Locale_LOCALE_BROWSER
	case storage.LocaleEnGB:
		return nommiev1.Locale_LOCALE_EN_GB
	case storage.LocaleFrFR:
		return nommiev1.Locale_LOCALE_FR_FR
	case storage.LocaleDeDE:
		return nommiev1.Locale_LOCALE_DE_DE
	case storage.LocaleEsES:
		return nommiev1.Locale_LOCALE_ES_ES
	case storage.LocaleItIT:
		return nommiev1.Locale_LOCALE_IT_IT
	}
	return nommiev1.Locale_LOCALE_UNSPECIFIED
}

// localeFromWire returns the stored language. The interceptor has refused a
// request whose locale is unspecified or undefined.
func localeFromWire(locale nommiev1.Locale) storage.Locale {
	switch locale {
	case nommiev1.Locale_LOCALE_BROWSER:
		return storage.LocaleBrowser
	case nommiev1.Locale_LOCALE_EN_GB:
		return storage.LocaleEnGB
	case nommiev1.Locale_LOCALE_FR_FR:
		return storage.LocaleFrFR
	case nommiev1.Locale_LOCALE_DE_DE:
		return storage.LocaleDeDE
	case nommiev1.Locale_LOCALE_ES_ES:
		return storage.LocaleEsES
	case nommiev1.Locale_LOCALE_IT_IT:
		return storage.LocaleItIT
	case nommiev1.Locale_LOCALE_UNSPECIFIED:
	}
	return 0
}

func adminUserToWire(user storage.AdminUser) *nommiev1.AdminUser {
	return &nommiev1.AdminUser{
		User:      &nommiev1.User{Id: int64(user.ID), DisplayName: user.DisplayName, Admin: user.Admin},
		Email:     user.Email,
		CreatedAt: timestamppb.New(user.CreatedAt),
	}
}

func auditActionToWire(action storage.AuditAction) nommiev1.AuditAction {
	switch action {
	case storage.AuditBootstrapAdmin:
		return nommiev1.AuditAction_AUDIT_ACTION_BOOTSTRAP_ADMIN
	case storage.AuditGrantAdmin:
		return nommiev1.AuditAction_AUDIT_ACTION_GRANT_ADMIN
	case storage.AuditRevokeAdmin:
		return nommiev1.AuditAction_AUDIT_ACTION_REVOKE_ADMIN
	case storage.AuditDeleteGame:
		return nommiev1.AuditAction_AUDIT_ACTION_DELETE_GAME
	}
	return nommiev1.AuditAction_AUDIT_ACTION_UNSPECIFIED
}

func auditUserToWire(user *storage.AuditUser) *nommiev1.User {
	if user == nil {
		return nil
	}
	return &nommiev1.User{Id: int64(user.ID), DisplayName: user.DisplayName, Admin: user.Admin}
}

func auditEntryToWire(record storage.AuditRecord) *nommiev1.AuditEntry {
	entry := &nommiev1.AuditEntry{
		Id:     record.ID,
		At:     timestamppb.New(record.At),
		Action: auditActionToWire(record.Action),
		Actor:  auditUserToWire(record.Actor),
		Target: auditUserToWire(record.Target),
	}
	if game := record.Game; game != nil {
		entry.GameId = int64(game.ID)
		entry.GameName = game.Name
		entry.GamePhase = phaseToWire(game.Phase)
	}
	return entry
}

func deployStarterToWire(starter storage.DeployStarter) nommiev1.DeployStarter {
	switch starter {
	case storage.DeployManual:
		return nommiev1.DeployStarter_DEPLOY_STARTER_MANUAL
	case storage.DeployAutomatic:
		return nommiev1.DeployStarter_DEPLOY_STARTER_AUTOMATIC
	}
	return nommiev1.DeployStarter_DEPLOY_STARTER_UNSPECIFIED
}

// deployReportToWire splits the report's status into its lines, each at its
// first ": " into a name and a value, so that the page parses nothing. An
// empty line is left out; a line with no ": " is a name alone.
func deployReportToWire(report storage.DeployReport) *nommiev1.DeployReport {
	wire := &nommiev1.DeployReport{
		FinishedAt: timestamppb.New(report.FinishedAt),
		StartedBy:  deployStarterToWire(report.StartedBy),
		ExitCode:   int32(report.ExitCode),
		Tag:        report.Tag,
		Version:    report.Version,
	}
	if hold := report.Hold; hold != nil {
		wire.Hold = &nommiev1.DeployHold{
			HeldAt:  timestamppb.New(hold.HeldAt),
			Version: hold.Version,
			Reason:  hold.Reason,
		}
	}
	for line := range strings.Lines(report.Status) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		name, value, _ := strings.Cut(line, ": ")
		wire.Status = append(wire.Status, &nommiev1.DeployStatusLine{Name: name, Value: value})
	}
	return wire
}
