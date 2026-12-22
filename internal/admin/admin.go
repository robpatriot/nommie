// Package admin holds what an admin does to run the site: finding users,
// granting and revoking the admin role, reading the audit log, and reading
// the report of the environment's last deploy. Each
// change it makes is recorded in the audit log in the transaction of the
// change. An admin's deletion of a game belongs to the game service, which
// records it the same way.
package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
)

// MaxQuery is the most characters a search may have once trimmed.
const MaxQuery = 100

// ErrNotAdmin is returned when the person making a change is not an admin
// once the admins are locked: another admin revoked their role first.
var ErrNotAdmin = errors.New("the caller is not an admin")

// ErrOwnAdmin is returned when an admin asks to revoke their own role.
var ErrOwnAdmin = errors.New("an admin cannot revoke their own admin role")

// InvalidQueryError: the search is too long once trimmed, or holds a
// control character.
type InvalidQueryError struct {
	Length  int // in characters
	Control bool
}

func (e InvalidQueryError) Error() string {
	if e.Control {
		return "a search holds no control character"
	}
	return fmt.Sprintf("a search has at most %d characters, not %d", MaxQuery, e.Length)
}

// Service is the admin's operations over the pool's database.
type Service struct {
	pool *pgxpool.Pool
}

// New returns the service over the pool's database.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Search returns up to limit of the users whose display name or email holds
// the query, newest account first, continuing below after when it is not
// zero. The whitespace at the query's ends is removed first, and an empty
// query matches everyone. It refuses a query too long or with a control
// character with InvalidQueryError: Postgres refuses a NUL in text, and no
// name or email holds one of the others.
func (s *Service) Search(ctx context.Context, query string, after engine.PlayerID, limit int) ([]storage.AdminUser, error) {
	query = strings.TrimSpace(query)
	n := utf8.RuneCountInString(query)
	if n > MaxQuery {
		return nil, InvalidQueryError{Length: n}
	}
	if strings.ContainsFunc(query, unicode.IsControl) {
		return nil, InvalidQueryError{Length: n, Control: true}
	}
	return storage.SearchUsers(ctx, s.pool, query, after, limit)
}

// Grant makes target an admin at the instant at, on behalf of actor. It
// returns the target as it then stands, and whether the role changed: a
// grant to an admin changes and records nothing.
func (s *Service) Grant(ctx context.Context, actor, target engine.PlayerID, at time.Time) (storage.AdminUser, bool, error) {
	return s.set(ctx, actor, target, true, at)
}

// Revoke makes target an ordinary user at the instant at, on behalf of
// actor, as Grant does. It refuses to revoke the actor's own role with
// ErrOwnAdmin.
func (s *Service) Revoke(ctx context.Context, actor, target engine.PlayerID, at time.Time) (storage.AdminUser, bool, error) {
	return s.set(ctx, actor, target, false, at)
}

// set gives target the admin flag in one transaction, under the admins'
// lock. With the actor read again under the lock, and no admin able to
// revoke their own role, whoever makes a change is an admin who remains
// one: no change can remove the last admin, and two admins revoking each
// other cannot both succeed. It returns storage.ErrNoUser, wrapped, when
// there is no such target.
func (s *Service) set(ctx context.Context, actor, target engine.PlayerID, admin bool, at time.Time) (storage.AdminUser, bool, error) {
	var user storage.AdminUser
	var changed bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := storage.LockAdmins(ctx, tx); err != nil {
			return err
		}
		actorAdmin, err := storage.UserIsAdmin(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !actorAdmin {
			return ErrNotAdmin
		}
		if !admin && actor == target {
			return ErrOwnAdmin
		}
		was, err := storage.UserIsAdmin(ctx, tx, target)
		if err != nil {
			return err
		}
		if was != admin {
			if err := storage.SetUserAdmin(ctx, tx, target, admin); err != nil {
				return err
			}
			action := storage.AuditGrantAdmin
			if !admin {
				action = storage.AuditRevokeAdmin
			}
			err := storage.InsertAudit(ctx, tx, storage.AuditEntry{At: at, Action: action, Actor: actor, Target: target})
			if err != nil {
				return err
			}
			changed = true
		}
		user, err = storage.AdminUserByID(ctx, tx, target)
		return err
	})
	if err != nil {
		return storage.AdminUser{}, false, fmt.Errorf("setting whether user %d is an admin: %w", target, err)
	}
	return user, changed, nil
}

// AuditLog returns up to limit entries of the audit log, newest first,
// continuing below after when it is not zero.
func (s *Service) AuditLog(ctx context.Context, after int64, limit int) ([]storage.AuditRecord, error) {
	return storage.AuditLog(ctx, s.pool, after, limit)
}

// DeployReport returns the report the environment's last deploy wrote as it
// ended, and false when no deploy has written one.
func (s *Service) DeployReport(ctx context.Context) (storage.DeployReport, bool, error) {
	return storage.LastDeployReport(ctx, s.pool)
}
