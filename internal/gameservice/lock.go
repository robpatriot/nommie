package gameservice

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// ErrLocked is returned when someone may not open a locked game: they have
// no seat in it, have not given its code and are no admin.
var ErrLocked = errors.New("the game is locked")

// ErrWrongCode is returned when the code given is not the locked game's. It
// holds neither code, since errors are logged.
var ErrWrongCode = errors.New("that is not the game's code")

const (
	// joinCodeLength is the number of characters in a code. The schema
	// checks a code's form too.
	joinCodeLength = 4
	// joinCodeLetters and joinCodeDigits leave out the characters that are
	// easily confused: I, O, 0 and 1.
	joinCodeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	joinCodeDigits  = "23456789"
)

// newJoinCode draws a code. It starts with a letter: the page's router reads
// a value in an address as a number when it can, and 2E34 is one.
func newJoinCode() string {
	first := randomOf(joinCodeLetters)
	rest := make([]byte, joinCodeLength-1)
	for i := range rest {
		rest[i] = randomOf(joinCodeLetters + joinCodeDigits)
	}
	return string(first) + string(rest)
}

// anotherJoinCode draws a code that is not the one given.
func anotherJoinCode(old string) string {
	for {
		if code := newJoinCode(); code != old {
			return code
		}
	}
}

// randomOf returns one of the characters, each as likely as any other.
func randomOf(characters string) byte {
	// A byte past the last whole multiple would favour the first characters.
	limit := 256 - 256%len(characters)
	var b [1]byte
	for {
		// rand.Read never fails.
		_, _ = rand.Read(b[:])
		if int(b[0]) < limit {
			return characters[int(b[0])%len(characters)]
		}
	}
}

// tidyCode returns a code as typed in the form codes are stored in.
func tidyCode(code string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code))
}

// mayOpen returns nil if the player may be shown the game, or ErrLocked. A
// game that is not locked is open to everyone, and so costs no query.
func mayOpen(ctx context.Context, tx pgx.Tx, game storage.Game, player engine.PlayerID) error {
	if game.JoinCode == "" {
		return nil
	}
	viewer := engine.ViewerFor(game.State, player)
	if _, seated := viewer.Seat(); seated {
		return nil
	}
	if _, away := viewer.AwayFrom(); away {
		return nil
	}
	entered, err := storage.HasEntry(ctx, tx, game.ID, player)
	if err != nil {
		return err
	}
	if entered {
		return nil
	}
	// An admin deletes a game from inside its room.
	admin, err := storage.UserIsAdmin(ctx, tx, player)
	if err != nil {
		return err
	}
	if !admin {
		return ErrLocked
	}
	return nil
}

// Enter lets the player into a locked game if the code is the game's: they
// may then open it and take a seat, until its host removes them. For someone
// who may open the game already it changes nothing, whatever the code. It
// never changes the game's version, since nobody else is shown any of it.
func (s *Service) Enter(ctx context.Context, id storage.GameID, player engine.PlayerID, code string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Locked, so that a removal cannot replace the code between the
		// comparison and the entry.
		game, err := storage.LoadForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := mayOpen(ctx, tx, game, player); !errors.Is(err, ErrLocked) {
			return err
		}
		if tidyCode(code) != game.JoinCode {
			return ErrWrongCode
		}
		return storage.AddEntry(ctx, tx, id, player)
	})
	if err != nil {
		return fmt.Errorf("entering game %d: %w", id, err)
	}
	return nil
}

// joinCodeFor returns the game's code if the player may pass it on: one
// playing a seat of a locked game that is not over.
func joinCodeFor(game storage.Game, player engine.PlayerID) string {
	if _, seated := engine.ViewerFor(game.State, player).Seat(); !seated || ended(game.State) {
		return ""
	}
	return game.JoinCode
}
