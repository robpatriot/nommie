//go:build integration

package storage_test

import (
	"strconv"
	"testing"

	"github.com/robpatriot/nommie/internal/testdb"
)

// The database refuses a pause outside 0 to 10000, however it is written.
func TestPauseMsConstraint(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	user := newUser(t, tx)

	for _, bad := range []int{-1, 10001, -2000, 100000} {
		requireRefused(t, tx, "an update to a pause of "+strconv.Itoa(bad), checkViolation, "",
			`UPDATE user_settings SET pause_ms = $2 WHERE user_id = $1`, user, bad)
	}
	for _, good := range []int{0, 1, 10000} {
		if err := refused(t, tx, `UPDATE user_settings SET pause_ms = $2 WHERE user_id = $1`, user, good); err != nil {
			t.Errorf("an update to a pause of %d is refused: %v", good, err)
		}
	}

	// A row written afresh is held to the same limit.
	if _, err := tx.Exec(t.Context(), `DELETE FROM user_settings WHERE user_id = $1`, user); err != nil {
		t.Fatalf("deleting the settings: %v", err)
	}
	for _, bad := range []int{-1, 10001} {
		requireRefused(t, tx, "an insert with a pause of "+strconv.Itoa(bad), checkViolation, "",
			`INSERT INTO user_settings (user_id, pause_ms) VALUES ($1, $2)`, user, bad)
	}
	for _, good := range []int{0, 10000} {
		if err := refused(t, tx, `INSERT INTO user_settings (user_id, pause_ms) VALUES ($1, $2)`, user, good); err != nil {
			t.Errorf("an insert with a pause of %d is refused: %v", good, err)
		}
	}
}
