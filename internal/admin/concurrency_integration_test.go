//go:build integration

package admin_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/admin"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/testdb"
)

var at = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func (e *env) isAdmin(id engine.PlayerID) bool {
	e.t.Helper()
	var admin bool
	if err := e.pool.QueryRow(e.t.Context(), "SELECT is_admin FROM users WHERE id = $1", int64(id)).Scan(&admin); err != nil {
		e.t.Fatalf("reading the flag of user %d: %v", id, err)
	}
	return admin
}

func (e *env) auditCount() int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.t.Context(), "SELECT count(*) FROM admin_audit").Scan(&n); err != nil {
		e.t.Fatalf("counting audit entries: %v", err)
	}
	return n
}

// failAuditInserts makes every insert into admin_audit raise.
func (e *env) failAuditInserts() {
	e.t.Helper()
	owner := testdb.Owner(e.t, e.pool)
	for _, q := range []string{
		`CREATE FUNCTION refuse_audit() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'audit insert refused'; END $$`,
		`CREATE TRIGGER refuse_audit BEFORE INSERT ON admin_audit
			FOR EACH ROW EXECUTE FUNCTION refuse_audit()`,
	} {
		if _, err := owner.Exec(e.t.Context(), q); err != nil {
			e.t.Fatalf("creating the failing trigger: %v", err)
		}
	}
}

// Two admins who revoke each other at the same moment: one call succeeds, the
// other is refused as NOT_ADMIN, and exactly one of them remains an admin.
func TestTwoAdminsRevokingEachOtherCannotBothSucceed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for round := range 30 {
		a, b := e.admin(), e.admin()
		type result struct {
			changed bool
			err     error
		}
		var wg sync.WaitGroup
		ready := make(chan struct{})
		results := make([]result, 2)
		for i, pair := range [][2]engine.PlayerID{{a, b}, {b, a}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-ready
				_, changed, err := e.svc.Revoke(t.Context(), pair[0], pair[1], at)
				results[i] = result{changed, err}
			}()
		}
		close(ready)
		wg.Wait()

		var ok, refused int
		for _, r := range results {
			switch {
			case r.err == nil && r.changed:
				ok++
			case errors.Is(r.err, admin.ErrNotAdmin):
				refused++
			default:
				t.Fatalf("round %d: a revoke answered changed=%v, err=%v", round, r.changed, r.err)
			}
		}
		if ok != 1 || refused != 1 {
			t.Fatalf("round %d: %d succeeded and %d were refused, want one of each", round, ok, refused)
		}
		if e.isAdmin(a) == e.isAdmin(b) {
			t.Fatalf("round %d: admin flags are %v and %v, want exactly one admin", round, e.isAdmin(a), e.isAdmin(b))
		}
	}
	// Each round that succeeded wrote one revoke entry.
	if n := e.auditCount(); n != 30 {
		t.Errorf("audit entries = %d, want 30", n)
	}
}

// The entry and the change it records are stored together or not at all.
func TestGrantAndRevokeFailWhenTheAuditInsertFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	actor := e.admin()
	ordinary := e.user("", "")
	otherAdmin := e.admin()
	e.failAuditInserts()

	if _, _, err := e.svc.Grant(t.Context(), actor, ordinary, at); err == nil {
		t.Error("Grant returned no error though the audit insert fails")
	}
	if e.isAdmin(ordinary) {
		t.Error("Grant left the flag set though the audit insert failed")
	}
	if _, _, err := e.svc.Revoke(t.Context(), actor, otherAdmin, at); err == nil {
		t.Error("Revoke returned no error though the audit insert fails")
	}
	if !e.isAdmin(otherAdmin) {
		t.Error("Revoke cleared the flag though the audit insert failed")
	}
	if n := e.auditCount(); n != 0 {
		t.Errorf("audit entries = %d, want 0", n)
	}

	// Changes that change nothing need no entry, so they still succeed.
	if _, changed, err := e.svc.Grant(t.Context(), actor, otherAdmin, at); err != nil || changed {
		t.Errorf("Grant to an admin: changed=%v, err=%v, want no change and no error", changed, err)
	}
	if _, changed, err := e.svc.Revoke(t.Context(), actor, ordinary, at); err != nil || changed {
		t.Errorf("Revoke of an ordinary user: changed=%v, err=%v, want no change and no error", changed, err)
	}
}
