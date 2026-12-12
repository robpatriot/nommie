// Package account holds a person's own account: reading it, changing their
// display name and changing their settings. It is also where the rule for a
// display name is written, which sign-in follows too.
package account

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

const (
	// MaxDisplayName is the most characters a display name may have.
	MaxDisplayName = 20
	// MaxPause is the longest pause a person may choose, in milliseconds. It
	// stops a mistyped value from holding the table for minutes.
	MaxPause = 10000
)

// InvalidNameError: the display name is empty or too long once its
// whitespace is tidied, or holds a control character.
type InvalidNameError struct {
	Length  int // in characters
	Control bool
}

func (e InvalidNameError) Error() string {
	if e.Control {
		return "a display name holds no control character"
	}
	return fmt.Sprintf("a display name has from 1 to %d characters, not %d", MaxDisplayName, e.Length)
}

// InvalidPauseError: the pause is outside 0 to MaxPause milliseconds.
type InvalidPauseError struct {
	Pause int32
}

func (e InvalidPauseError) Error() string {
	return fmt.Sprintf("a pause is from 0 to %d milliseconds, not %d", MaxPause, e.Pause)
}

// TidyName removes the whitespace at a name's ends and makes each run of it
// inside one space.
func TidyName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

// A Change sets one setting outright: ColourScheme, Theme, Locale,
// ConfirmCardPlay, PauseMs, PauseBetweenTricks or PauseAtRoundEnd.
//
//sumtype:decl
type Change interface {
	isChange()
}

type (
	ColourScheme       struct{ Value storage.ColourScheme }
	Theme              struct{ Value storage.Theme }
	Locale             struct{ Value storage.Locale }
	ConfirmCardPlay    struct{ Value bool }
	PauseMs            struct{ Value int32 }
	PauseBetweenTricks struct{ Value bool }
	PauseAtRoundEnd    struct{ Value bool }
)

func (ColourScheme) isChange()       {}
func (Theme) isChange()              {}
func (Locale) isChange()             {}
func (ConfirmCardPlay) isChange()    {}
func (PauseMs) isChange()            {}
func (PauseBetweenTricks) isChange() {}
func (PauseAtRoundEnd) isChange()    {}

// Service reads and changes accounts. Each operation is one statement.
type Service struct {
	pool *pgxpool.Pool
}

// New returns the service over the pool's database.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Get returns the person's account.
func (s *Service) Get(ctx context.Context, id engine.PlayerID) (storage.Account, error) {
	return storage.AccountByID(ctx, s.pool, id)
}

// SetDisplayName tidies the name's whitespace, stores it and returns the
// account as it then stands. It refuses a name that is then empty or too
// long, or that holds a control character, with InvalidNameError. Postgres
// refuses a NUL in text, and the other control characters have no place in
// a name shown to others.
func (s *Service) SetDisplayName(ctx context.Context, id engine.PlayerID, name string) (storage.Account, error) {
	name = TidyName(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > MaxDisplayName {
		return storage.Account{}, InvalidNameError{Length: n}
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return storage.Account{}, InvalidNameError{Length: utf8.RuneCountInString(name), Control: true}
	}
	return storage.SetDisplayName(ctx, s.pool, id, name)
}

// Set makes the change and returns the account as it then stands. It
// refuses a pause outside the range with InvalidPauseError.
func (s *Service) Set(ctx context.Context, id engine.PlayerID, change Change) (storage.Account, error) {
	switch change := change.(type) {
	case ColourScheme:
		return storage.SetColourScheme(ctx, s.pool, id, change.Value)
	case Theme:
		return storage.SetTheme(ctx, s.pool, id, change.Value)
	case Locale:
		return storage.SetLocale(ctx, s.pool, id, change.Value)
	case ConfirmCardPlay:
		return storage.SetConfirmCardPlay(ctx, s.pool, id, change.Value)
	case PauseMs:
		if change.Value < 0 || change.Value > MaxPause {
			return storage.Account{}, InvalidPauseError{Pause: change.Value}
		}
		return storage.SetPauseMs(ctx, s.pool, id, change.Value)
	case PauseBetweenTricks:
		return storage.SetPauseBetweenTricks(ctx, s.pool, id, change.Value)
	case PauseAtRoundEnd:
		return storage.SetPauseAtRoundEnd(ctx, s.pool, id, change.Value)
	}
	return storage.Account{}, fmt.Errorf("%T is not a change of setting", change)
}
