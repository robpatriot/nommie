//go:build integration

package migrations_test

import (
	"testing"
)

const checkViolation = "23514"

// The three hold columns are null together or set together.
func TestDeployReportTakesAllThreeHoldColumnsOrNone(t *testing.T) {
	t.Parallel()
	owner := newDatabase(t)
	mustExec(t, owner, `INSERT INTO deploy_report
		(started_by, exit_code, tag, version, status, held_at, held_version, held_reason)
		VALUES ('manual', 0, 't', 'v', 's', now(), 'v1.3', 'SITE_BACKENDS is missing')`)
	const statement = "UPDATE deploy_report SET held_reason = NULL"
	_, err := owner.Exec(t.Context(), statement)
	assertCode(t, err, checkViolation, statement)
	mustExec(t, owner, "UPDATE deploy_report SET held_at = NULL, held_version = NULL, held_reason = NULL")
}
