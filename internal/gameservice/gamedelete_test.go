//go:build integration

package gameservice_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
)

// rowsOfGame counts, for each table that holds rows of a game, the rows of
// that game. The tables are found in the catalogue, so a table added later is
// counted too.
func (e *env) rowsOfGame(id storage.GameID) map[string]int {
	e.t.Helper()
	ctx := e.t.Context()
	rows, err := e.pool.Query(ctx, `SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'game_id'`)
	if err != nil {
		e.t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	counts := map[string]int{}
	for _, name := range names {
		var n int
		q := "SELECT count(*) FROM " + pgx.Identifier{name}.Sanitize() + " WHERE game_id = $1"
		if err := e.pool.QueryRow(ctx, q, int64(id)).Scan(&n); err != nil {
			e.t.Fatal(err)
		}
		counts[name] = n
	}
	var n int
	if err := e.pool.QueryRow(ctx, "SELECT count(*) FROM games WHERE id = $1", int64(id)).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	counts["games"] = n
	return counts
}

// playOut moves a game, whose seats the human and AI players hold, to its end.
func (e *env) playOut(id storage.GameID, human engine.PlayerID) {
	e.t.Helper()
	for range 3000 {
		v := e.view(id, human)
		if _, done := v.View.(engine.FinishedView); done {
			return
		}
		seat, ok := toAct(v.View)
		if !ok {
			e.t.Fatalf("no one is to act in a %T", v.View)
		}
		if mine, seated := viewerOf(v.View).Seat(); seated && mine == seat {
			e.move(id, human, legalMove(e.t, v.View))
		} else {
			e.aiMove(id, human)
		}
	}
	e.t.Fatal("the game did not finish in 3000 moves")
}

func TestDeleteByTheHostOfAPregame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	otherID, otherHost := e.pregame()
	other := e.view(otherID, otherHost)
	otherRows := e.rowsOfGame(otherID)

	if e.rowsOfGame(id)["game_seats"] != 2 {
		t.Fatalf("an unstarted game of two stores %v", e.rowsOfGame(id))
	}
	change, err := e.svc.Delete(t.Context(), id, host, e.view(id, host).Version)
	if err != nil {
		t.Fatal(err)
	}
	if !change.Deleted || change.Version != 0 {
		t.Errorf("Delete answered %+v, want Deleted and version 0", change)
	}
	for table, n := range e.rowsOfGame(id) {
		if n != 0 {
			t.Errorf("%d rows remain in %s", n, table)
		}
	}
	if _, err := e.svc.View(t.Context(), id, host); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("View of the deleted game: %v, want ErrNoGame", err)
	}
	// A game that is gone answers every call as missing.
	if _, err := e.svc.Delete(t.Context(), id, host, 1); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("Delete of the deleted game: %v, want ErrNoGame", err)
	}
	if _, err := e.svc.ChangeTable(t.Context(), id, guest, 1, engine.SetReady{Ready: true}, time.Now()); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("ChangeTable on the deleted game: %v, want ErrNoGame", err)
	}
	sameGame(t, e.view(otherID, otherHost), other)
	if got := e.rowsOfGame(otherID); !maps.Equal(got, otherRows) {
		t.Errorf("the other game stored %v, now %v", otherRows, got)
	}
}

func TestDeleteByTheHostOfAGameInProgress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	// Some play, so that there are bids, tricks and plays to remove.
	e.advanceUntil(id, host, func(v engine.View) bool {
		p, ok := v.(engine.PlayingView)
		return ok && len(p.Plays) >= 2
	})
	rows := e.rowsOfGame(id)
	for _, table := range []string{"games", "game_seats", "rounds", "bids", "tricks", "plays"} {
		if rows[table] == 0 {
			t.Fatalf("a game in progress has no rows in %s: %v", table, rows)
		}
	}
	change, err := e.svc.Delete(t.Context(), id, host, e.view(id, host).Version)
	if err != nil {
		t.Fatal(err)
	}
	if !change.Deleted || change.Version != 0 {
		t.Errorf("Delete answered %+v, want Deleted and version 0", change)
	}
	for table, n := range e.rowsOfGame(id) {
		if n != 0 {
			t.Errorf("%d rows remain in %s", n, table)
		}
	}
}

func TestDeleteRefusedToThoseWhoAreNotTheHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, build := range map[string]func() (storage.GameID, engine.PlayerID, engine.PlayerID){
		"an unstarted game": func() (storage.GameID, engine.PlayerID, engine.PlayerID) {
			id, host := e.pregame()
			guest := e.user()
			e.table(id, guest, engine.Join{})
			return id, host, guest
		},
		"a game in progress": func() (storage.GameID, engine.PlayerID, engine.PlayerID) {
			id, users := e.started(2)
			return id, users[0], users[1]
		},
	} {
		t.Run(name, func(t *testing.T) {
			id, host, guest := build()
			stranger := e.user()
			viewer := e.user()
			e.view(id, viewer) // looking at a game gives no seat
			before := e.view(id, host)
			rows := e.rowsOfGame(id)
			for who, p := range map[string]engine.PlayerID{"a seated player": guest, "a stranger": stranger, "a viewer": viewer} {
				_, err := e.svc.Delete(t.Context(), id, p, before.Version)
				if !errors.Is(err, gameservice.ErrNotHost) {
					t.Errorf("Delete by %s: %v, want ErrNotHost", who, err)
				}
			}
			sameGame(t, e.view(id, host), before)
			if got := e.rowsOfGame(id); !maps.Equal(got, rows) {
				t.Errorf("rows were %v, now %v", rows, got)
			}
		})
	}
}

func TestDeleteChecksTheVersionFirst(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	e.table(id, e.user(), engine.Join{})
	before := e.view(id, host)

	var conflict gameservice.VersionConflictError
	if _, err := e.svc.Delete(t.Context(), id, host, before.Version-1); !errors.As(err, &conflict) ||
		conflict.Sent != before.Version-1 || conflict.Current != before.Version {
		t.Errorf("Delete at a stale version: %v, want a conflict between %d and %d", err, before.Version-1, before.Version)
	}
	// Even someone who may not delete is told first that the game moved on.
	if _, err := e.svc.Delete(t.Context(), id, e.user(), before.Version-1); !errors.As(err, &conflict) {
		t.Errorf("Delete by a stranger at a stale version: %v, want a version conflict", err)
	}
	if _, err := e.svc.Delete(t.Context(), id, host, 0); !errors.Is(err, gameservice.ErrNoVersion) {
		t.Errorf("Delete with no version: %v, want ErrNoVersion", err)
	}
	if _, err := e.svc.Delete(t.Context(), missingGame, host, 1); !errors.Is(err, storage.ErrNoGame) {
		t.Errorf("Delete of a missing game: %v, want ErrNoGame", err)
	}
	sameGame(t, e.view(id, host), before)
}

// A finished game and an abandoned one cannot be deleted by their host.
func TestDeleteRefusedForAFinishedGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	e.playOut(id, host)
	before := e.view(id, host)
	rows := e.rowsOfGame(id)

	_, err := e.svc.Delete(t.Context(), id, host, before.Version)
	var over gameservice.GameOverError
	if !errors.As(err, &over) || over.Phase != engine.PhaseFinished {
		t.Fatalf("Delete of a finished game by its host: %v, want GameOverError for the finished phase", err)
	}
	sameGame(t, e.view(id, host), before)
	if got := e.rowsOfGame(id); !maps.Equal(got, rows) {
		t.Errorf("rows were %v, now %v", rows, got)
	}
}

func TestDeleteRefusedForAnAbandonedGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(1)
	host := users[0]
	e.table(id, host, engine.Leave{})
	before := e.view(id, host)
	if _, ok := before.View.(engine.AbandonedView); !ok {
		t.Fatalf("the last human left, and the game is %T, want it abandoned", before.View)
	}
	rows := e.rowsOfGame(id)

	_, err := e.svc.Delete(t.Context(), id, host, before.Version)
	var over gameservice.GameOverError
	if !errors.As(err, &over) || over.Phase != engine.PhaseAbandoned {
		t.Fatalf("Delete of an abandoned game by the one who left last: %v, want GameOverError for the abandoned phase", err)
	}
	sameGame(t, e.view(id, host), before)
	if got := e.rowsOfGame(id); !maps.Equal(got, rows) {
		t.Errorf("rows were %v, now %v", rows, got)
	}
}

// The host is the person the engine names: after the host leaves it is the
// next, and the one who left may no longer delete.
func TestDeleteBelongsToTheCurrentHost(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, build := range map[string]func() (storage.GameID, engine.PlayerID, engine.PlayerID){
		"an unstarted game": func() (storage.GameID, engine.PlayerID, engine.PlayerID) {
			id, host := e.pregame()
			guest := e.user()
			e.table(id, guest, engine.Join{})
			return id, host, guest
		},
		"a game in progress": func() (storage.GameID, engine.PlayerID, engine.PlayerID) {
			id, users := e.started(2)
			return id, users[0], users[1]
		},
	} {
		t.Run(name, func(t *testing.T) {
			id, host, guest := build()
			e.table(id, host, engine.Leave{})
			_, err := e.svc.Delete(t.Context(), id, host, e.view(id, guest).Version)
			if !errors.Is(err, gameservice.ErrNotHost) {
				t.Fatalf("Delete by the former host: %v, want ErrNotHost", err)
			}
			change, err := e.svc.Delete(t.Context(), id, guest, e.view(id, guest).Version)
			if err != nil || !change.Deleted {
				t.Fatalf("Delete by the new host: %+v, %v", change, err)
			}
		})
	}
}
