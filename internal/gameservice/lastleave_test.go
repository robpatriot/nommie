//go:build integration

package gameservice_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/testdb"
)

// Tests of the last human playing leaving a started game. AI players here make
// the first move allowed, so they bid as low as they can, and a person who
// bids as high as they can chooses the trump.

// highMove is a move for the viewer: the highest bid offered, else any offered.
func highMove(t *testing.T, v engine.View) engine.Action {
	t.Helper()
	if b, ok := v.(engine.BiddingView); ok {
		for _, o := range slices.Backward(b.Options) {
			if o.Reason == 0 {
				return engine.Bid{Tricks: o.Tricks}
			}
		}
	}
	return legalMove(t, v)
}

// until plays the game, with person the only human playing, until it is in the
// phase and it is, or is not, the person's move.
func (e *env) until(id storage.GameID, person engine.PlayerID, phase engine.Phase, theirs bool) {
	e.t.Helper()
	for range 400 {
		v := e.view(id, person)
		seat, ok := toAct(v.View)
		if !ok {
			e.t.Fatalf("no one is to act in a %T", v.View)
		}
		mine, seated := viewerOf(v.View).Seat()
		due := seated && mine == seat
		if v.View.Phase() == phase && due == theirs {
			return
		}
		if due {
			e.move(id, person, highMove(e.t, v.View))
		} else {
			e.aiMove(id, person)
		}
	}
	e.t.Fatalf("phase %v with the person due %v did not arise", phase, theirs)
}

// leaveLast has person, the last human playing, leave, and checks everything
// the leave must answer and remove.
func (e *env) leaveLast(id storage.GameID, person engine.PlayerID, waited ...engine.PlayerID) {
	e.t.Helper()
	version := e.view(id, person).Version
	c, err := e.svc.ChangeTable(e.t.Context(), id, person, version, engine.Leave{}, time.Now())
	if err != nil {
		e.t.Fatalf("the last human leaving: %v", err)
	}
	if !c.Deleted || c.Version != 0 || !c.Lobby || c.AIDue {
		e.t.Errorf("Change is Deleted %v, Version %d, Lobby %v, AIDue %v; want true, 0, true, false",
			c.Deleted, c.Version, c.Lobby, c.AIDue)
	}
	sameWaited(e.t, "the last human leaving", c.Waited, waited...)
	for table, n := range e.rowsOfGame(id) {
		if n != 0 {
			e.t.Errorf("%d rows remain in %s", n, table)
		}
	}
	if _, err := e.svc.View(e.t.Context(), id, person); !errors.Is(err, storage.ErrNoGame) {
		e.t.Errorf("View of the deleted game: %v, want ErrNoGame", err)
	}
}

// In each phase, whether the game waits on the person leaving or on an AI
// player, with completed rounds stored, and among AI players the host added.
func TestTheLastHumanLeavingDeletesTheGameInEveryPhase(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		phase  engine.Phase
		theirs bool
		round  int // completed rounds are stored before this one; 1 for none
	}{
		{"bidding, their turn", engine.PhaseBidding, true, 1},
		{"bidding, an AI's turn", engine.PhaseBidding, false, 1},
		{"trump selection, their turn", engine.PhaseTrumpSelection, true, 1},
		{"trump selection, an AI's turn", engine.PhaseTrumpSelection, false, 1},
		{"playing, their turn", engine.PhasePlaying, true, 1},
		{"playing, an AI's turn", engine.PhasePlaying, false, 1},
		{"after completed rounds", engine.PhasePlaying, true, 6},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t, firstAllowed{})
			id, users := e.started(1)
			person := users[0]
			if c.round > 1 {
				id = e.copyOf(id, c.round)
				if rows := e.rowsOfGame(id); rows["rounds"] < 2 || rows["round_scores"] == 0 {
					t.Fatalf("no completed rounds are stored: %v", rows)
				}
			}
			// An AI's turn to choose trump arises when the person bids low.
			if c.phase == engine.PhaseTrumpSelection && !c.theirs {
				e.advanceUntil(id, person, func(v engine.View) bool {
					seat, ok := toAct(v)
					mine, _ := viewerOf(v).Seat()
					return ok && v.Phase() == c.phase && seat != mine
				})
			} else {
				e.until(id, person, c.phase, c.theirs)
			}
			if c.theirs {
				if !slices.Contains(e.waiting(person), id) {
					t.Fatal("the game is not in the list of the person due")
				}
				e.leaveLast(id, person, person)
			} else {
				e.leaveLast(id, person)
			}
			e.requireNotListed("after the leave", id, person)
		})
	}
}

// The other seats are held by stand-ins, or by stand-ins and AI players the
// host added, and the stand-ins have played. The game goes from the lobby and
// from the live games of everyone who held or left a seat, and answers every
// call as missing.
func TestTheLastHumanLeavingAmongStandInsDeletesTheGame(t *testing.T) {
	t.Parallel()
	for _, humans := range []int{engine.Seats, 2} {
		name := "stand-ins only"
		if humans == 2 {
			name = "stand-ins and AI players the host added"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t, firstAllowed{})
			id, users := e.started(humans)
			last := users[humans-1]
			// Everyone else leaves, the host among them.
			for _, u := range users[:humans-1] {
				version := e.view(id, last).Version
				c := e.table(id, u, engine.Leave{})
				if c.Deleted || c.Version != version+1 {
					t.Fatalf("a leave with a human still playing: %+v, want the game kept at %d", c, version+1)
				}
			}
			// Play through a round, so the stand-ins' moves are stored.
			e.advanceUntil(id, last, func(v engine.View) bool { return roundsCompleted(v) == 1 })
			rows := e.rowsOfGame(id)
			if rows["stand_in_bids"] == 0 || rows["stand_in_plays"] == 0 {
				t.Fatalf("no moves of stand-ins are stored: %v", rows)
			}
			for _, u := range users {
				e.requireLive(u, 1)
			}
			other, otherHost := e.pregame()
			otherRows := e.rowsOfGame(other)

			waited := humansDue(t, e.view(id, last).View)
			version := e.view(id, last).Version
			e.leaveLast(id, last, waited...)

			for _, u := range users {
				e.requireLive(u, 0)
				e.requireNotListed("after the deletion", id, u)
			}
			games, err := e.svc.LobbyGames(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(games) != 1 || games[0].ID != other {
				t.Errorf("the lobby lists %v, want only game %d", games, other)
			}
			if got := e.rowsOfGame(other); !reflect.DeepEqual(got, otherRows) {
				t.Errorf("another game, of %d, stored %v, now %v", otherHost, otherRows, got)
			}

			ctx, now := t.Context(), time.Now()
			for _, u := range users {
				_, view := e.svc.View(ctx, id, u)
				_, back := e.svc.ChangeTable(ctx, id, u, version, engine.TakeSeatBack{}, now)
				_, join := e.svc.ChangeTable(ctx, id, u, version, engine.Join{}, now)
				_, leave := e.svc.ChangeTable(ctx, id, u, version, engine.Leave{}, now)
				_, move := e.svc.Move(ctx, id, u, version, engine.Bid{}, now)
				_, del := e.svc.Delete(ctx, id, u, version, now)
				_, rename := e.svc.Rename(ctx, id, u, version, "again")
				_, turn := e.svc.ReadAITurn(ctx, id)
				for call, err := range map[string]error{
					"View": view, "TakeSeatBack": back, "Join": join, "Leave": leave,
					"Move": move, "Delete": del, "Rename": rename, "ReadAITurn": turn,
				} {
					if !errors.Is(err, storage.ErrNoGame) {
						t.Errorf("%s by %d on the deleted game: %v, want ErrNoGame", call, u, err)
					}
				}
			}
		})
	}
}

// A failure of the deletion itself, or at the commit after it, leaves the game
// as it was.
func TestAFailedLastLeaveLeavesTheGameAsItWas(t *testing.T) {
	t.Parallel()
	for name, trigger := range map[string]string{
		"the deletion is refused": `CREATE TRIGGER refuse_delete BEFORE DELETE ON games
			FOR EACH ROW EXECUTE FUNCTION refuse_delete()`,
		"the commit is refused": `CREATE CONSTRAINT TRIGGER refuse_delete AFTER DELETE ON games
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_delete()`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnvWith(t, firstAllowed{})
			id, users := e.started(1)
			person := users[0]
			e.until(id, person, engine.PhasePlaying, true)
			before := e.view(id, person)
			rows := e.storedRows(id)

			owner := testdb.Owner(t, e.pool)
			for _, q := range []string{
				`CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS
					$$ BEGIN RAISE EXCEPTION 'deleting a game is refused'; END $$`,
				trigger,
			} {
				if _, err := owner.Exec(t.Context(), q); err != nil {
					t.Fatalf("creating the failing trigger: %v", err)
				}
			}

			_, err := e.svc.ChangeTable(t.Context(), id, person, before.Version, engine.Leave{}, time.Now())
			if err == nil {
				t.Fatal("the leave succeeded though the game could not be deleted")
			}
			sameGame(t, e.view(id, person), before)
			if got := e.storedRows(id); !reflect.DeepEqual(got, rows) {
				t.Errorf("stored rows changed:\n%v\nwas\n%v", got, rows)
			}
			if !slices.Contains(e.waiting(person), id) {
				t.Error("the game left the list of the person due")
			}

			if _, err := owner.Exec(t.Context(), "DROP TRIGGER refuse_delete ON games"); err != nil {
				t.Fatal(err)
			}
			e.leaveLast(id, person, person)
		})
	}
}

// The last two humans leaving from the same version: the second is refused and
// the game remains, whether the two come one after the other or at once.
func TestTheLastTwoHumansLeavingFromOneVersionKeepTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, users := e.started(2)

	// left checks the game after one of the two has left, and gives the seat
	// back.
	left := func(leaver, stayer engine.PlayerID, version int64) {
		t.Helper()
		v := e.view(id, stayer)
		if _, playing := viewerOf(v.View).Seat(); !playing || v.Version != version+1 {
			t.Fatalf("the other human is playing %v at version %d, want true at %d", playing, v.Version, version+1)
		}
		e.table(id, leaver, engine.TakeSeatBack{})
	}

	version := e.view(id, users[0]).Version
	e.table(id, users[0], engine.Leave{})
	rows := e.storedRows(id)
	_, err := e.svc.ChangeTable(t.Context(), id, users[1], version, engine.Leave{}, time.Now())
	var conflict gameservice.VersionConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("a last leave at a stale version: %v, want a VersionConflictError", err)
	}
	if got := e.storedRows(id); !reflect.DeepEqual(got, rows) {
		t.Fatalf("a refused leave changed the rows:\n%v\nwas\n%v", got, rows)
	}
	left(users[0], users[1], version)

	for range 8 {
		version := e.view(id, users[0]).Version
		errs := together(2, func(i int) error {
			_, err := e.svc.ChangeTable(t.Context(), id, users[i], version, engine.Leave{}, time.Now())
			return err
		})
		won := 0
		if errs[0] != nil {
			won = 1
		}
		if errs[won] != nil {
			t.Fatalf("both were refused: %v and %v", errs[0], errs[1])
		}
		if !errors.As(errs[1-won], &conflict) {
			t.Fatalf("the other leave: %v, want a VersionConflictError", errs[1-won])
		}
		left(users[won], users[1-won], version)
	}
}
