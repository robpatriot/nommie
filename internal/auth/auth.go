// Package auth signs people in and knows who is making a request.
// The identity provider says who a person is; this package decides
// whether they may have an account, keeps their session, and gives each
// request its user.
//
// It is the layer that opens transactions for accounts and sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/robpatriot/nommie/internal/account"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/nametext"
	"github.com/robpatriot/nommie/internal/notify"
	"github.com/robpatriot/nommie/internal/storage"
)

const (
	// IdleLifetime is how long a session lasts without being used, and
	// AbsoluteLifetime how long it lasts however much it is used.
	IdleLifetime     = 14 * 24 * time.Hour
	AbsoluteLifetime = 90 * 24 * time.Hour
	// TouchInterval is the least time between two recordings of a session's
	// use. Without it every call would write to the database.
	TouchInterval = time.Hour
)

var (
	// ErrSignedOut: the request carries no session, or one that has ended.
	// No other error means signed out: a session that could not be looked up
	// may well be valid.
	ErrSignedOut = errors.New("signed out")
	// ErrRestricted: the person has no account and the allowlist does not
	// let them create one.
	ErrRestricted = errors.New("sign-up is restricted")
	// ErrUnverified: the identity provider has not verified the email.
	ErrUnverified = errors.New("the email is not verified")
	// ErrInvalidIdentity: the identity provider's answer lacks a subject or
	// a usable email.
	ErrInvalidIdentity = errors.New("the identity is incomplete")
)

// Config holds the settings of sign-in. The configuration loader has checked
// them.
type Config struct {
	// PublicURL is the origin people reach the site at, such as
	// https://nommie.example, with no path.
	PublicURL string
	// IssuerURL is the OpenID Connect issuer that signs people in.
	IssuerURL string
	// ClientID and ClientSecret are this site's credentials there.
	ClientID     string
	ClientSecret string
	// Allowlist says who may create an account.
	Allowlist Allowlist
	// AdminEmail, normalized, is the email that becomes admin while no admin
	// exists. Empty means nobody.
	AdminEmail string
}

// Service signs people in and out and resolves sessions.
type Service struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	cfg    Config
	secure bool
	origin *http.CrossOriginProtection
	// client makes the calls to the identity provider.
	client *http.Client

	// mu guards provider, which is discovered on first use and not at
	// start-up, so that the identity provider being down never stops the
	// server starting: people already signed in can still play.
	mu       sync.Mutex
	provider *provider
}

type provider struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// New returns the service. It contacts nothing.
func New(pool *pgxpool.Pool, log *slog.Logger, cfg Config) (*Service, error) {
	origin := http.NewCrossOriginProtection()
	// A proxy in front may present a different host to this server than the
	// browser used; the public origin is same-origin whatever it does.
	if err := origin.AddTrustedOrigin(cfg.PublicURL); err != nil {
		return nil, fmt.Errorf("trusting the public origin: %w", err)
	}
	return &Service{
		pool:   pool,
		log:    log,
		cfg:    cfg,
		secure: strings.HasPrefix(cfg.PublicURL, "https://"),
		origin: origin,
		client: &http.Client{Timeout: providerTimeout},
	}, nil
}

// Identity is what the identity provider vouches for.
type Identity struct {
	// Subject is the provider's id for the account. It never changes.
	Subject       string
	Email         string
	EmailVerified bool
	// Name is the person's name there. It may be empty.
	Name string
}

// SignIn gives the person a session that begins at now, creating their
// account if they have none and may have one, and returns the session's
// token. It applies these rules:
//
//   - Someone with an account always signs in; the allowlist is not checked
//     again. Their stored email follows the identity's.
//   - Someone without one gets an account only if the allowlist allows
//     their email, else ErrRestricted.
//   - While no admin exists, the person whose email is the configured admin
//     email becomes admin, with or without an account, whatever the
//     allowlist says.
//
// The session whose token is replaces, if any, is ended: it is the one the
// browser held before. Sessions that have ended by now are removed.
func (s *Service) SignIn(ctx context.Context, identity Identity, now time.Time, replaces string) (string, storage.User, error) {
	email := NormalizeEmail(identity.Email)
	if identity.Subject == "" || !ValidEmail(email) {
		return "", storage.User{}, ErrInvalidIdentity
	}
	if !identity.EmailVerified {
		return "", storage.User{}, ErrUnverified
	}

	token, hash, err := newToken()
	if err != nil {
		return "", storage.User{}, err
	}
	var user storage.User
	var created bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		bootstrap := false
		if s.cfg.AdminEmail != "" && email == s.cfg.AdminEmail {
			if err := storage.LockAdmins(ctx, tx); err != nil {
				return err
			}
			exists, err := storage.AdminExists(ctx, tx)
			if err != nil {
				return err
			}
			bootstrap = !exists
		}

		user, err = storage.UserBySubject(ctx, tx, identity.Subject)
		switch {
		case errors.Is(err, storage.ErrNoUser):
			if !bootstrap && !s.cfg.Allowlist.Allows(email) {
				return ErrRestricted
			}
			user, err = storage.CreateUser(ctx, tx, storage.NewUser{
				Subject:     identity.Subject,
				Email:       email,
				DisplayName: displayName(identity.Name),
			})
			if err != nil {
				return err
			}
			created = true
		case err != nil:
			return err
		case user.Email != email:
			if err := storage.SetUserEmail(ctx, tx, user.ID, email); err != nil {
				return err
			}
			user.Email = email
		}

		if bootstrap && !user.Admin {
			if err := storage.SetUserAdmin(ctx, tx, user.ID, true); err != nil {
				return err
			}
			// Recorded with the grant, so the audit log says how the first
			// admin came to be one.
			if err := storage.InsertAudit(ctx, tx, storage.AuditEntry{At: now, Action: storage.AuditBootstrapAdmin, Target: user.ID}); err != nil {
				return err
			}
			user.Admin = true
			s.log.InfoContext(ctx, "made the bootstrap admin", "user_id", int64(user.ID))
		}

		if replaces != "" {
			if err := endSession(ctx, tx, hashToken(replaces)); err != nil {
				return err
			}
		}
		return storage.CreateSession(ctx, tx, hash, user.ID, now, now.Add(AbsoluteLifetime))
	})
	if errors.Is(err, ErrRestricted) {
		s.log.InfoContext(ctx, "sign-up refused by the allowlist", "email_hash", maskEmail(email))
		return "", storage.User{}, ErrRestricted
	}
	if err != nil {
		return "", storage.User{}, fmt.Errorf("signing in: %w", err)
	}
	s.log.InfoContext(ctx, "signed in", "user_id", int64(user.ID), "new_account", created)
	// Housekeeping, outside the transaction: there it would lock rows that
	// other sign-ins also delete, and the sign-in has succeeded without it.
	if err := storage.DeleteEndedSessions(ctx, s.pool, now, now.Add(-IdleLifetime)); err != nil {
		s.log.WarnContext(ctx, "removing ended sessions", "error", err)
	}
	return token, user, nil
}

// Authenticate returns the user of the session with the token, as of now.
// It returns ErrSignedOut when there is no such session or it has ended;
// any other error means the answer is not known.
func (s *Service) Authenticate(ctx context.Context, token string, now time.Time) (storage.User, error) {
	if token == "" {
		return storage.User{}, ErrSignedOut
	}
	hash := hashToken(token)
	session, err := storage.SessionByTokenHash(ctx, s.pool, hash)
	if errors.Is(err, storage.ErrNoSession) {
		return storage.User{}, ErrSignedOut
	}
	if err != nil {
		return storage.User{}, fmt.Errorf("authenticating: %w", err)
	}
	if ended(session.SessionTimes, now) {
		return storage.User{}, ErrSignedOut
	}
	if now.Sub(session.LastSeenAt) >= TouchInterval {
		// The session is valid whether or not its use gets recorded.
		if err := storage.TouchSession(ctx, s.pool, hash, now); err != nil {
			s.log.WarnContext(ctx, "recording the use of a session", "error", err)
		}
	}
	return session.User, nil
}

// ended reports whether a session with the times has ended by now: the one
// rule that says so, for a request and for an open stream alike.
func ended(times storage.SessionTimes, now time.Time) bool {
	return !now.Before(times.ExpiresAt) || !now.Before(times.LastSeenAt.Add(IdleLifetime))
}

// Ended returns those of the sessions that have ended by now, by the rule of
// Authenticate: one that is not stored has. It records none as used. An
// error means the answer is not known for any of them.
func (s *Service) Ended(ctx context.Context, sessions []storage.TokenHash, now time.Time) ([]storage.TokenHash, error) {
	times, err := storage.SessionTimesOf(ctx, s.pool, sessions)
	if err != nil {
		return nil, fmt.Errorf("looking for ended sessions: %w", err)
	}
	var over []storage.TokenHash
	for _, session := range sessions {
		if t, stored := times[session]; !stored || ended(t, now) {
			over = append(over, session)
		}
	}
	return over, nil
}

// SignOut ends the session with the token. Ending one that does not exist
// is no error.
func (s *Service) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return endSession(ctx, tx, hashToken(token))
	})
	if err != nil {
		return fmt.Errorf("signing out: %w", err)
	}
	return nil
}

// endSession deletes the session, if it is stored, and announces its end.
func endSession(ctx context.Context, tx pgx.Tx, session storage.TokenHash) error {
	user, deleted, err := storage.DeleteSession(ctx, tx, session)
	if err != nil || !deleted {
		return err
	}
	return notify.SessionsEnded(ctx, tx, user)
}

// Renew gives the user a second session beside the one given, and returns
// its token and when it ends however much it is used, which is when the one
// given does: renewing never makes a session outlast its AbsoluteLifetime.
// The one given goes on. It returns ErrSignedOut when that has ended by now.
func (s *Service) Renew(ctx context.Context, user engine.PlayerID, session storage.TokenHash, now time.Time) (string, time.Time, error) {
	token, hash, err := newToken()
	if err != nil {
		return "", time.Time{}, err
	}
	var expiresAt time.Time
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := lockSession(ctx, tx, user, session, now)
		if err != nil {
			return err
		}
		expiresAt = current.ExpiresAt
		return storage.CreateSession(ctx, tx, hash, user, now, expiresAt)
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("renewing a session: %w", err)
	}
	s.log.InfoContext(ctx, "renewed a session", "user_id", int64(user))
	return token, expiresAt, nil
}

// SignOutElsewhere ends every session of the user but the one given. It
// returns ErrSignedOut, and ends none, when that one has ended by now.
func (s *Service) SignOutElsewhere(ctx context.Context, user engine.PlayerID, session storage.TokenHash, now time.Time) error {
	var deleted int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := lockSession(ctx, tx, user, session, now); err != nil {
			return err
		}
		var err error
		if deleted, err = storage.DeleteOtherSessions(ctx, tx, user, session); err != nil || deleted == 0 {
			return err
		}
		return notify.SessionsEnded(ctx, tx, user)
	})
	if err != nil {
		return fmt.Errorf("signing out elsewhere: %w", err)
	}
	s.log.InfoContext(ctx, "signed out elsewhere", "user_id", int64(user), "sessions", deleted)
	return nil
}

// lockSession locks the user and returns the session, or ErrSignedOut when it
// has ended by now. The lock keeps Renew and SignOutElsewhere apart: without
// it, a stolen session being renewed as its owner signs out everywhere else
// could leave a new session that the deletion never saw.
func lockSession(ctx context.Context, tx pgx.Tx, user engine.PlayerID, session storage.TokenHash, now time.Time) (storage.Session, error) {
	if err := storage.LockUser(ctx, tx, user); err != nil {
		return storage.Session{}, err
	}
	current, err := storage.SessionByTokenHash(ctx, tx, session)
	if errors.Is(err, storage.ErrNoSession) || (err == nil && ended(current.SessionTimes, now)) {
		return storage.Session{}, ErrSignedOut
	}
	return current, err
}

// newToken returns a new session token and the hash it is stored under. The
// token is 256 random bits: knowing it is the whole proof of the session.
func newToken() (string, storage.TokenHash, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", storage.TokenHash{}, fmt.Errorf("drawing a session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

func hashToken(token string) storage.TokenHash {
	return sha256.Sum256([]byte(token))
}

// defaultDisplayName names a new user for whom the identity provider gives no
// usable name. Names are not unique, so several users may have it, and it is
// stored once for every reader, so it is not translated.
const defaultDisplayName = "Player"

// displayName returns a new user's display name: the name from the
// identity provider, cut to the most characters a name may have, or
// defaultDisplayName. It is never made from the email, which only admins
// may see. Hidden characters are removed, not refused: nobody is there to
// correct the name.
func displayName(name string) string {
	name = cleanName(name)
	if name == "" {
		return defaultDisplayName
	}
	if utf8.RuneCountInString(name) > account.MaxDisplayName {
		// The cut may fall inside an emoji and leave a joiner at the end.
		name = cleanName(string([]rune(name)[:account.MaxDisplayName]))
	}
	return name
}

// cleanName returns a name as account.SetDisplayName would accept it, but
// for its length. The whitespace is tidied before the hidden characters go,
// so that a tab becomes a space, and again after, since one may have stood
// between two spaces.
func cleanName(name string) string {
	return account.TidyName(nametext.Clean(account.TidyName(name)))
}

// maskEmail returns what the logs may hold of an email: enough of its hash
// to tell two apart, from which the email cannot be read.
func maskEmail(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:6])
}
