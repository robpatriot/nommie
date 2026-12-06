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

// CreateUser adds a user who is not an admin. If a user with the subject
// already exists, which a racing first sign-in can cause, it returns that
// user with the email brought up to date and changes nothing else.
func CreateUser(ctx context.Context, tx pgx.Tx, user NewUser) (User, error) {
	row, err := db.New(tx).InsertUser(ctx, db.InsertUserParams{
		Subject:     user.Subject,
		Email:       user.Email,
		DisplayName: user.DisplayName,
	})
	if err != nil {
		return User{}, fmt.Errorf("creating a user: %w", err)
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

// Session is a stored session with its user.
type Session struct {
	User      User
	CreatedAt time.Time
	// LastSeenAt is when the session was last recorded as used.
	LastSeenAt time.Time
	// ExpiresAt is when the session ends however much it is used.
	ExpiresAt time.Time
}

// CreateSession stores a session that begins, and was last used, at now.
func CreateSession(ctx context.Context, tx pgx.Tx, tokenHash [TokenHashSize]byte, user engine.PlayerID, now, expiresAt time.Time) error {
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
func SessionByTokenHash(ctx context.Context, conn Conn, tokenHash [TokenHashSize]byte) (Session, error) {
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
		CreatedAt:  row.CreatedAt.Time,
		LastSeenAt: row.LastSeenAt.Time,
		ExpiresAt:  row.ExpiresAt.Time,
	}, nil
}

// TouchSession records that a session was used at now. It never moves the
// time backwards, and a session that does not exist is left alone.
func TouchSession(ctx context.Context, conn Conn, tokenHash [TokenHashSize]byte, now time.Time) error {
	err := db.New(conn).TouchSession(ctx, db.TouchSessionParams{TokenHash: tokenHash[:], LastSeenAt: timestamp(now)})
	if err != nil {
		return fmt.Errorf("recording the use of a session: %w", err)
	}
	return nil
}

// DeleteSession ends a session. Ending one that does not exist is no error.
func DeleteSession(ctx context.Context, conn Conn, tokenHash [TokenHashSize]byte) error {
	if err := db.New(conn).DeleteSession(ctx, tokenHash[:]); err != nil {
		return fmt.Errorf("deleting a session: %w", err)
	}
	return nil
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
