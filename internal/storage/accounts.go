package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage/db"
)

// A Conn runs statements: a transaction or a pool. The functions that take
// one run a single statement, which needs no transaction around it.
type Conn interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// User is an account.
type User struct {
	ID engine.PlayerID
	// Email is the verified email of the user's latest sign-in. It is
	// personal data: never log it.
	Email       string
	DisplayName string
	Admin       bool
}

// NewUser is what a first sign-in knows of a user.
type NewUser struct {
	// Subject is the identity provider's id for the account.
	Subject     string
	Email       string
	DisplayName string
}

// ErrNoUser is returned when no user matches.
var ErrNoUser = errors.New("no such user")

// ErrNoSession is returned when no session has the token hash asked for.
var ErrNoSession = errors.New("no such session")

// UserBySubject returns the user with the identity provider's id, or
// ErrNoUser.
func UserBySubject(ctx context.Context, tx pgx.Tx, subject string) (User, error) {
	row, err := db.New(tx).UserBySubject(ctx, subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNoUser
	}
	if err != nil {
		return User{}, fmt.Errorf("finding a user by subject: %w", err)
	}
	return User{ID: engine.PlayerID(row.ID), Email: row.Email, DisplayName: row.DisplayName, Admin: row.IsAdmin}, nil
}

// DisplayNames returns the display name of each of the users. A user that
// does not exist has no entry.
func DisplayNames(ctx context.Context, tx pgx.Tx, users []engine.PlayerID) (map[engine.PlayerID]string, error) {
	ids := make([]int64, len(users))
	for i, user := range users {
		ids[i] = int64(user)
	}
	rows, err := db.New(tx).DisplayNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("reading display names: %w", err)
	}
	names := make(map[engine.PlayerID]string, len(rows))
	for _, row := range rows {
		names[engine.PlayerID(row.ID)] = row.DisplayName
	}
	return names, nil
}

// CreateUser adds a user who is not an admin, with the default settings. If
// a user with the subject already exists, which a racing first sign-in can
// cause, it returns that user with the email brought up to date and changes
// nothing else.
func CreateUser(ctx context.Context, tx pgx.Tx, user NewUser) (User, error) {
	row, err := db.New(tx).InsertUser(ctx, db.InsertUserParams{
		Subject:     user.Subject,
		Email:       user.Email,
		DisplayName: user.DisplayName,
	})
	if err != nil {
		return User{}, fmt.Errorf("creating a user: %w", err)
	}
	if err := db.New(tx).InsertUserSettings(ctx, row.ID); err != nil {
		return User{}, fmt.Errorf("creating the settings of user %d: %w", row.ID, err)
	}
	return User{ID: engine.PlayerID(row.ID), Email: row.Email, DisplayName: row.DisplayName, Admin: row.IsAdmin}, nil
}

// SetUserEmail records a user's email.
func SetUserEmail(ctx context.Context, tx pgx.Tx, id engine.PlayerID, email string) error {
	if err := db.New(tx).SetUserEmail(ctx, db.SetUserEmailParams{ID: int64(id), Email: email}); err != nil {
		return fmt.Errorf("recording the email of user %d: %w", id, err)
	}
	return nil
}

// SetUserAdmin makes a user an admin or an ordinary user.
func SetUserAdmin(ctx context.Context, tx pgx.Tx, id engine.PlayerID, admin bool) error {
	n, err := db.New(tx).SetUserAdmin(ctx, db.SetUserAdminParams{ID: int64(id), IsAdmin: admin})
	if err != nil {
		return fmt.Errorf("setting whether user %d is an admin: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("setting whether user %d is an admin: %w", id, ErrNoUser)
	}
	return nil
}

// LockUser makes every other transaction that calls it for the user wait
// until this one ends. What was read before it may have changed while it
// waited, so read after it. It returns ErrNoUser when there is no such user.
func LockUser(ctx context.Context, tx pgx.Tx, user engine.PlayerID) error {
	_, err := db.New(tx).LockUser(ctx, int64(user))
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoUser
	}
	if err != nil {
		return fmt.Errorf("locking user %d: %w", user, err)
	}
	return nil
}

// LockAdmins makes every other transaction that calls it wait until this one
// ends. Call it before deciding anything from AdminExists, so that two
// transactions cannot both decide from the same answer.
func LockAdmins(ctx context.Context, tx pgx.Tx) error {
	if err := db.New(tx).LockAdmins(ctx); err != nil {
		return fmt.Errorf("locking the admins: %w", err)
	}
	return nil
}

// AdminExists reports whether any user is an admin.
func AdminExists(ctx context.Context, tx pgx.Tx) (bool, error) {
	exists, err := db.New(tx).AdminExists(ctx)
	if err != nil {
		return false, fmt.Errorf("looking for an admin: %w", err)
	}
	return exists, nil
}

// TokenHashSize is the length of a session's token hash, a SHA-256.
const TokenHashSize = 32

// TokenHash is what a session is stored under. It is an alias, so that a
// package need not import this one to handle it.
type TokenHash = [TokenHashSize]byte

// SessionTimes holds what decides whether a session has ended.
type SessionTimes struct {
	// LastSeenAt is when the session was last recorded as used.
	LastSeenAt time.Time
	// ExpiresAt is when the session ends however much it is used.
	ExpiresAt time.Time
}

// Session is a stored session with its user.
type Session struct {
	User      User
	CreatedAt time.Time
	SessionTimes
}

// CreateSession stores a session that begins, and was last used, at now.
func CreateSession(ctx context.Context, tx pgx.Tx, tokenHash TokenHash, user engine.PlayerID, now, expiresAt time.Time) error {
	err := db.New(tx).InsertSession(ctx, db.InsertSessionParams{
		TokenHash: tokenHash[:],
		UserID:    int64(user),
		CreatedAt: timestamp(now),
		ExpiresAt: timestamp(expiresAt),
	})
	if err != nil {
		return fmt.Errorf("creating a session for user %d: %w", user, err)
	}
	return nil
}

// SessionByTokenHash returns the session with the token hash, or
// ErrNoSession. It does not judge whether the session has ended.
func SessionByTokenHash(ctx context.Context, conn Conn, tokenHash TokenHash) (Session, error) {
	row, err := db.New(conn).SessionByTokenHash(ctx, tokenHash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("finding a session: %w", err)
	}
	return Session{
		User: User{
			ID:          engine.PlayerID(row.UserID),
			Email:       row.Email,
			DisplayName: row.DisplayName,
			Admin:       row.IsAdmin,
		},
		CreatedAt:    row.CreatedAt.Time,
		SessionTimes: SessionTimes{LastSeenAt: row.LastSeenAt.Time, ExpiresAt: row.ExpiresAt.Time},
	}, nil
}

// TouchSession records that a session was used at now. It never moves the
// time backwards, and a session that does not exist is left alone.
func TouchSession(ctx context.Context, conn Conn, tokenHash TokenHash, now time.Time) error {
	err := db.New(conn).TouchSession(ctx, db.TouchSessionParams{TokenHash: tokenHash[:], LastSeenAt: timestamp(now)})
	if err != nil {
		return fmt.Errorf("recording the use of a session: %w", err)
	}
	return nil
}

// DeleteSession ends a session and returns the user whose it was. deleted is
// false, and there is no user, when there was no such session, which is no
// error.
func DeleteSession(ctx context.Context, conn Conn, tokenHash TokenHash) (user engine.PlayerID, deleted bool, err error) {
	id, err := db.New(conn).DeleteSession(ctx, tokenHash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("deleting a session: %w", err)
	}
	return engine.PlayerID(id), true, nil
}

// DeleteOtherSessions ends every session of the user but the one with the
// token hash keep, and returns how many it ended.
func DeleteOtherSessions(ctx context.Context, conn Conn, user engine.PlayerID, keep TokenHash) (int64, error) {
	deleted, err := db.New(conn).DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{UserID: int64(user), Keep: keep[:]})
	if err != nil {
		return 0, fmt.Errorf("deleting the other sessions of user %d: %w", user, err)
	}
	return deleted, nil
}

// SessionTimesOf returns the times of the sessions with the token hashes. A
// session that does not exist is left out. It does not judge whether one has
// ended.
func SessionTimesOf(ctx context.Context, conn Conn, tokenHashes []TokenHash) (map[TokenHash]SessionTimes, error) {
	hashes := make([][]byte, len(tokenHashes))
	for i := range tokenHashes {
		hashes[i] = tokenHashes[i][:]
	}
	rows, err := db.New(conn).SessionTimes(ctx, hashes)
	if err != nil {
		return nil, fmt.Errorf("reading the times of sessions: %w", err)
	}
	times := make(map[TokenHash]SessionTimes, len(rows))
	for _, row := range rows {
		times[TokenHash(row.TokenHash)] = SessionTimes{LastSeenAt: row.LastSeenAt.Time, ExpiresAt: row.ExpiresAt.Time}
	}
	return times, nil
}

// DeleteEndedSessions removes every session that expired at or before now,
// or was last used at or before unusedSince.
func DeleteEndedSessions(ctx context.Context, conn Conn, now, unusedSince time.Time) error {
	err := db.New(conn).DeleteEndedSessions(ctx, db.DeleteEndedSessionsParams{
		Now:         timestamp(now),
		UnusedSince: timestamp(unusedSince),
	})
	if err != nil {
		return fmt.Errorf("deleting ended sessions: %w", err)
	}
	return nil
}

func timestamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// ColourScheme is whether a person's page is light or dark.
type ColourScheme int

const (
	// ColourSchemeSystem follows the device's own choice.
	ColourSchemeSystem ColourScheme = iota + 1
	ColourSchemeLight
	ColourSchemeDark
)

// Theme is the look of a person's page.
type Theme int

const (
	ThemeStandard Theme = iota + 1
	ThemeHighRoller
	ThemeOldtime
)

// Locale is the language a person's page is shown in.
type Locale int

const (
	// LocaleBrowser uses the browser's language.
	LocaleBrowser Locale = iota + 1
	LocaleEnGB
	LocaleFrFR
	LocaleDeDE
	LocaleEsES
	LocaleItIT
)

// Settings are a person's choices of how their page looks and plays.
type Settings struct {
	ColourScheme    ColourScheme
	Theme           Theme
	Locale          Locale
	ConfirmCardPlay bool
	// PauseMs is how long the page holds a finished trick or round, in
	// milliseconds. The database refuses one outside 0 to 10000.
	PauseMs            int32
	PauseBetweenTricks bool
	PauseAtRoundEnd    bool
}

// Account is a user as they see themselves: who they are and their
// settings. It holds no email.
type Account struct {
	ID          engine.PlayerID
	DisplayName string
	Admin       bool
	Settings    Settings
}

// AccountByID returns the user's account, or ErrNoUser if the user or their
// settings are missing.
func AccountByID(ctx context.Context, conn Conn, id engine.PlayerID) (Account, error) {
	row, err := db.New(conn).AccountByID(ctx, int64(id))
	return accountOf(row, err, "reading the account of user %d", id)
}

// SetDisplayName stores the user's display name as it is given, and returns
// the account as it then stands.
func SetDisplayName(ctx context.Context, conn Conn, id engine.PlayerID, name string) (Account, error) {
	row, err := db.New(conn).SetDisplayName(ctx, db.SetDisplayNameParams{ID: int64(id), DisplayName: name})
	return accountOf(db.AccountByIDRow(row), err, "setting the display name of user %d", id)
}

// SetColourScheme changes one setting and returns the account as it then
// stands. Each of the setters that follow does the same for its own.
func SetColourScheme(ctx context.Context, conn Conn, id engine.PlayerID, scheme ColourScheme) (Account, error) {
	column, err := colourSchemeColumn(scheme)
	if err != nil {
		return Account{}, err
	}
	row, err := db.New(conn).SetColourScheme(ctx, db.SetColourSchemeParams{UserID: int64(id), ColourScheme: column})
	return accountOf(db.AccountByIDRow(row), err, "setting the colour scheme of user %d", id)
}

func SetTheme(ctx context.Context, conn Conn, id engine.PlayerID, theme Theme) (Account, error) {
	column, err := themeColumn(theme)
	if err != nil {
		return Account{}, err
	}
	row, err := db.New(conn).SetTheme(ctx, db.SetThemeParams{UserID: int64(id), Theme: column})
	return accountOf(db.AccountByIDRow(row), err, "setting the theme of user %d", id)
}

func SetLocale(ctx context.Context, conn Conn, id engine.PlayerID, locale Locale) (Account, error) {
	column, err := localeColumn(locale)
	if err != nil {
		return Account{}, err
	}
	row, err := db.New(conn).SetLocale(ctx, db.SetLocaleParams{UserID: int64(id), Locale: column})
	return accountOf(db.AccountByIDRow(row), err, "setting the language of user %d", id)
}

func SetConfirmCardPlay(ctx context.Context, conn Conn, id engine.PlayerID, confirm bool) (Account, error) {
	row, err := db.New(conn).SetConfirmCardPlay(ctx, db.SetConfirmCardPlayParams{UserID: int64(id), ConfirmCardPlay: confirm})
	return accountOf(db.AccountByIDRow(row), err, "setting whether user %d confirms a card", id)
}

func SetPauseMs(ctx context.Context, conn Conn, id engine.PlayerID, pause int32) (Account, error) {
	row, err := db.New(conn).SetPauseMs(ctx, db.SetPauseMsParams{UserID: int64(id), PauseMs: pause})
	return accountOf(db.AccountByIDRow(row), err, "setting the pause of user %d", id)
}

func SetPauseBetweenTricks(ctx context.Context, conn Conn, id engine.PlayerID, pause bool) (Account, error) {
	row, err := db.New(conn).SetPauseBetweenTricks(ctx, db.SetPauseBetweenTricksParams{UserID: int64(id), PauseBetweenTricks: pause})
	return accountOf(db.AccountByIDRow(row), err, "setting whether user %d pauses between tricks", id)
}

func SetPauseAtRoundEnd(ctx context.Context, conn Conn, id engine.PlayerID, pause bool) (Account, error) {
	row, err := db.New(conn).SetPauseAtRoundEnd(ctx, db.SetPauseAtRoundEndParams{UserID: int64(id), PauseAtRoundEnd: pause})
	return accountOf(db.AccountByIDRow(row), err, "setting whether user %d pauses at a round's end", id)
}

// accountOf turns the row every account query returns into an account. The
// queries' rows are of different types with the same fields, so each is
// converted to this one.
func accountOf(row db.AccountByIDRow, err error, doing string, id engine.PlayerID) (Account, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNoUser
	}
	if err != nil {
		return Account{}, fmt.Errorf(doing+": %w", id, err)
	}
	scheme, err := colourSchemeOf(row.ColourScheme)
	if err != nil {
		return Account{}, fmt.Errorf(doing+": %w", id, err)
	}
	theme, err := themeOf(row.Theme)
	if err != nil {
		return Account{}, fmt.Errorf(doing+": %w", id, err)
	}
	locale, err := localeOf(row.Locale)
	if err != nil {
		return Account{}, fmt.Errorf(doing+": %w", id, err)
	}
	return Account{
		ID:          engine.PlayerID(row.ID),
		DisplayName: row.DisplayName,
		Admin:       row.IsAdmin,
		Settings: Settings{
			ColourScheme:       scheme,
			Theme:              theme,
			Locale:             locale,
			ConfirmCardPlay:    row.ConfirmCardPlay,
			PauseMs:            row.PauseMs,
			PauseBetweenTricks: row.PauseBetweenTricks,
			PauseAtRoundEnd:    row.PauseAtRoundEnd,
		},
	}, nil
}
