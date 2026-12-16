//go:build integration

package gameservice_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/testdb"
)

// The entry and the deletion it records are stored together or not at all.
func TestAdminDeleteFailsWhenTheAuditInsertFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, _ := e.pregame()
	admin := e.user()
	e.makeAdmin(admin)
	before := e.view(id, admin)
	rows := e.rowsOfGame(id)

	owner := testdb.Owner(t, e.pool)
	for _, q := range []string{
		`CREATE FUNCTION refuse_audit() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'audit insert refused'; END $$`,
		`CREATE TRIGGER refuse_audit BEFORE INSERT ON admin_audit
			FOR EACH ROW EXECUTE FUNCTION refuse_audit()`,
	} {
		if _, err := owner.Exec(t.Context(), q); err != nil {
			t.Fatalf("creating the failing trigger: %v", err)
		}
	}

	_, err := e.svc.Delete(t.Context(), id, admin, before.Version, time.Now())
	if err == nil {
		t.Fatal("an admin's Delete returned no error though the audit insert fails")
	}
	if errors.Is(err, gameservice.ErrNotHost) {
		t.Errorf("Delete refused as ErrNotHost, want the audit failure: %v", err)
	}
	sameGame(t, e.view(id, admin), before)
	after := e.rowsOfGame(id)
	for table, n := range rows {
		if after[table] != n {
			t.Errorf("rows in %s were %d, now %d", table, n, after[table])
		}
	}
}
