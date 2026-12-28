//go:build integration

package migrations_test

import (
	"fmt"
	"testing"
)

const checkViolation = "23514"

// holdValues are a value for each of the three hold columns, as SQL.
var holdValues = []struct{ column, value string }{
	{"held_at", "'2026-12-23T17:04:05Z'"},
	{"held_version", "'v1.3'"},
	{"held_reason", "'SITE_BACKENDS is missing'"},
}

// The three hold columns are null together or set together, for a row written
// whole and for a row changed.
func TestDeployReportTakesAllThreeHoldColumnsOrNone(t *testing.T) {
	t.Parallel()
	owner, _, _ := steppedDatabase(t)

	// Every choice of which columns are set.
	for set := range 1 << len(holdValues) {
		var values [3]string
		count := 0
		for i, h := range holdValues {
			values[i] = "NULL"
			if set&(1<<i) != 0 {
				values[i] = h.value
				count++
			}
		}
		whole := count == 0 || count == len(holdValues)

		insert := fmt.Sprintf(`INSERT INTO deploy_report
			(started_by, exit_code, tag, version, status, held_at, held_version, held_reason)
			VALUES ('manual', 0, 't', 'v', 's', %s, %s, %s)`, values[0], values[1], values[2])
		update := fmt.Sprintf("UPDATE deploy_report SET held_at = %s, held_version = %s, held_reason = %s",
			values[0], values[1], values[2])
		// From no hold, and from a hold.
		starts := []string{
			"INSERT INTO deploy_report (started_by, exit_code, tag, version, status) VALUES ('manual', 0, 't', 'v', 's')",
			fmt.Sprintf(`INSERT INTO deploy_report
				(started_by, exit_code, tag, version, status, held_at, held_version, held_reason)
				VALUES ('manual', 0, 't', 'v', 's', %s, %s, %s)`,
				holdValues[0].value, holdValues[1].value, holdValues[2].value),
		}

		mustExec(t, owner, "DELETE FROM deploy_report")
		_, err := owner.Exec(t.Context(), insert)
		switch {
		case whole && err != nil:
			t.Errorf("%s: %v", insert, err)
		case !whole:
			assertCode(t, err, checkViolation, insert)
		}

		for _, start := range starts {
			mustExec(t, owner, "DELETE FROM deploy_report")
			mustExec(t, owner, start)
			_, err := owner.Exec(t.Context(), update)
			switch {
			case whole && err != nil:
				t.Errorf("%s: %v", update, err)
			case !whole:
				assertCode(t, err, checkViolation, update)
			}
		}
	}
}

// The restricted role reads the hold columns and changes none of them.
func TestStepLetsTheRoleOnlyReadTheHoldColumns(t *testing.T) {
	t.Parallel()
	owner, role, password := steppedDatabase(t)
	mustExec(t, owner, `INSERT INTO deploy_report
		(started_by, exit_code, tag, version, status, held_at, held_version, held_reason)
		VALUES ('manual', 0, 't', 'v', 's', now(), 'v1.3', 'a fault')`)
	conn := mustConnectAs(t, owner, role, password)

	var version, reason string
	if err := conn.QueryRow(t.Context(),
		"SELECT held_version, held_reason FROM deploy_report WHERE held_at IS NOT NULL").Scan(&version, &reason); err != nil ||
		version != "v1.3" || reason != "a fault" {
		t.Errorf("reading the hold: %q, %q, %v", version, reason, err)
	}

	for _, h := range holdValues {
		assertRefused(t, conn, "UPDATE deploy_report SET "+h.column+" = "+h.value)
		assertRefused(t, conn, "UPDATE deploy_report SET "+h.column+" = DEFAULT")
		for _, right := range []string{"INSERT", "UPDATE"} {
			if got := queryText(t, owner,
				"SELECT has_column_privilege($1, 'deploy_report', $2, $3)::text", role, h.column, right); got != "false" {
				t.Errorf("the role's %s right on %s = %s, want false", right, h.column, got)
			}
		}
	}
	assertRefused(t, conn, "UPDATE deploy_report SET held_at = NULL, held_version = NULL, held_reason = NULL")
}
