//go:build integration

package storage_test

import (
	"sync"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

var defaultSettings = storage.Settings{
	ColourScheme:       storage.ColourSchemeSystem,
	Theme:              storage.ThemeStandard,
	Locale:             storage.LocaleBrowser,
	ConfirmCardPlay:    true,
	PauseMs:            2000,
	PauseBetweenTricks: true,
	PauseAtRoundEnd:    true,
}

// A user made through CreateUser has a settings row, with the defaults.
func TestCreateUserMakesTheSettingsRow(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	id := newUser(t, tx)

	var rows int
	if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM user_settings WHERE user_id = $1`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("%d settings rows, want 1", rows)
	}
	account, err := storage.AccountByID(t.Context(), tx, id)
	if err != nil {
		t.Fatalf("reading the account: %v", err)
	}
	if account.ID != id || account.Settings != defaultSettings {
		t.Errorf("account %+v, want the defaults %+v", account, defaultSettings)
	}
}

// A second creation with the same subject, as a racing first sign-in makes,
// leaves one row, and the first one's settings are kept.
func TestCreateUserAgainForTheSameSubjectLeavesOneSettingsRow(t *testing.T) {
	t.Parallel()
	tx := testdb.Tx(t)
	in := storage.NewUser{Subject: "same-subject", Email: "a@example.test", DisplayName: "Sam"}
	first, err := storage.CreateUser(t.Context(), tx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.SetTheme(t.Context(), tx, first.ID, storage.ThemeOldtime); err != nil {
		t.Fatal(err)
	}
	again, err := storage.CreateUser(t.Context(), tx, in)
	if err != nil {
		t.Fatalf("the second creation: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("the second creation made user %d, want %d", again.ID, first.ID)
	}
	var rows int
	if err := tx.QueryRow(t.Context(), `SELECT count(*) FROM user_settings WHERE user_id = $1`, first.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("%d settings rows, want 1", rows)
	}
	account, err := storage.AccountByID(t.Context(), tx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if account.Settings.Theme != storage.ThemeOldtime {
		t.Errorf("the theme is %v, want the one set before the second creation", account.Settings.Theme)
	}
}

// Two transactions that create the one account at once, as two first sign-ins
// do, each succeed and leave exactly one user and one settings row.
func TestRacingCreationsOfOneUserLeaveOneSettingsRow(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	in := storage.NewUser{Subject: "racing-subject", Email: "r@example.test", DisplayName: "Rae"}

	const racers = 4
	ids := make([]engine.PlayerID, racers)
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			tx, err := pool.Begin(t.Context())
			if err != nil {
				errs[i] = err
				return
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			user, err := storage.CreateUser(t.Context(), tx, in)
			if err != nil {
				errs[i] = err
				return
			}
			ids[i] = user.ID
			errs[i] = tx.Commit(t.Context())
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("racer %d: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("racers got users %v, want one", ids)
		}
	}

	var users, rows int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE subject = $1`, in.Subject).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM user_settings WHERE user_id = $1`, ids[0]).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if users != 1 || rows != 1 {
		t.Fatalf("%d users and %d settings rows, want 1 and 1", users, rows)
	}
	account, err := storage.AccountByID(t.Context(), pool, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if account.Settings != defaultSettings {
		t.Errorf("settings %+v, want the defaults", account.Settings)
	}
}
