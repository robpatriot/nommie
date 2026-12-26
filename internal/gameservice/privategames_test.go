//go:build integration

package gameservice_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/storage/storagetest"
)

// The characters of a join code, as the specification gives them.
const (
	privateAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	privateLetters  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
)

func requireCodeForm(t testing.TB, code string) {
	t.Helper()
	ok := len(code) == 4 && strings.IndexByte(privateLetters, code[0]) >= 0
	for i := 0; ok && i < len(code); i++ {
		ok = strings.IndexByte(privateAlphabet, code[i]) >= 0
	}
	if !ok {
		t.Fatalf("code %q is not four characters of %s with a letter first", code, privateAlphabet)
	}
}

// anotherCode returns a code of the right form that is not the one given.
func anotherCode(code string) string {
	last := "A"
	if code[3] == 'A' {
		last = "B"
	}
	return code[:3] + last
}

// lockedPregame creates a locked game and returns it, its host and its code.
func (e *env) lockedPregame() (storage.GameID, engine.PlayerID, string) {
	e.t.Helper()
	host := e.user()
	created, err := e.svc.CreateGame(e.t.Context(), host, "table", true)
	if err != nil {
		e.t.Fatalf("creating a locked game: %v", err)
	}
	code := e.view(created.ID, host).JoinCode
	requireCodeForm(e.t, code)
	return created.ID, host, code
}

func (e *env) enter(id storage.GameID, player engine.PlayerID, code string) {
	e.t.Helper()
	if err := e.svc.Enter(e.t.Context(), id, player, code); err != nil {
		e.t.Fatalf("player %d entering game %d: %v", player, id, err)
	}
}

// joined creates a user who enters the game with the code and takes a seat.
func (e *env) joined(id storage.GameID, code string) engine.PlayerID {
	e.t.Helper()
	p := e.user()
	e.enter(id, p, code)
	e.table(id, p, engine.Join{})
	return p
}

func (e *env) requireMayOpen(what string, id storage.GameID, player engine.PlayerID) {
	e.t.Helper()
	if _, err := e.svc.View(e.t.Context(), id, player); err != nil {
		e.t.Fatalf("%s: viewing the game: %v, want it open", what, err)
	}
}

func (e *env) requireShut(what string, id storage.GameID, player engine.PlayerID) {
	e.t.Helper()
	if _, err := e.svc.View(e.t.Context(), id, player); !errors.Is(err, gameservice.ErrLocked) {
		e.t.Fatalf("%s: viewing the game: %v, want ErrLocked", what, err)
	}
}

func (e *env) setAdmin(id engine.PlayerID, admin bool) {
	e.t.Helper()
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		return storage.SetUserAdmin(e.t.Context(), tx, id, admin)
	})
	if err != nil {
		e.t.Fatalf("setting whether user %d is an admin: %v", id, err)
	}
}

// seatedWithoutEntry returns a person who holds a seat and never gave the
// code: an admin who took the seat and is then no longer an admin.
func (e *env) seatedWithoutEntry(id storage.GameID) engine.PlayerID {
	e.t.Helper()
	p := e.user()
	e.setAdmin(p, true)
	e.table(id, p, engine.Join{})
	e.setAdmin(p, false)
	return p
}

func TestPrivateCreateGameLockedHasACodeAndOneNotLockedHasNone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, _, code := e.lockedPregame()
	requireCodeForm(t, code)

	id, host := e.pregame()
	if got := e.view(id, host).JoinCode; got != "" {
		t.Errorf("a game that is not locked shows its host the code %q", got)
	}
	var stored *string
	if err := e.pool.QueryRow(t.Context(), "SELECT join_code FROM games WHERE id = $1", int64(id)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Errorf("a game that is not locked stores the code %q", *stored)
	}
	// Anyone views it and takes a seat, with no code.
	stranger := e.user()
	e.requireMayOpen("a stranger to a game that is not locked", id, stranger)
	e.table(id, stranger, engine.Join{})
}

func TestPrivateEveryCodeHasTheFormOfACode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seen := map[string]bool{}
	var host engine.PlayerID
	for i := range 100 {
		// Fewer than the most live games a person may be in.
		if i%10 == 0 {
			host = e.user()
		}
		created, err := e.svc.CreateGame(t.Context(), host, "table", true)
		if err != nil {
			t.Fatal(err)
		}
		code := e.view(created.ID, host).JoinCode
		requireCodeForm(t, code)
		seen[code] = true
	}
	if len(seen) < 90 {
		t.Errorf("100 games have only %d different codes", len(seen))
	}
}

func TestPrivateEnteringIgnoresWhiteSpaceAndCase(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, _, code := e.lockedPregame()
	space := rapid.StringOfN(rapid.SampledFrom([]rune{' ', '\t', '\n', '\r', '\u00a0', '\u2003', '\u3000'}), 0, 3, -1)
	rapid.Check(t, func(rt *rapid.T) {
		var typed strings.Builder
		typed.WriteString(space.Draw(rt, "before"))
		for i := range len(code) {
			c := code[i : i+1]
			if rapid.Bool().Draw(rt, "lower") {
				c = strings.ToLower(c)
			}
			typed.WriteString(c)
			typed.WriteString(space.Draw(rt, "after"))
		}
		p := e.user()
		if err := e.svc.Enter(t.Context(), id, p, typed.String()); err != nil {
			rt.Fatalf("entering with %q for the code %q: %v", typed.String(), code, err)
		}
		if _, err := e.svc.View(t.Context(), id, p); err != nil {
			rt.Fatalf("viewing after entering with %q: %v", typed.String(), err)
		}
	})
}

func TestPrivateAnyOtherCodeIsRefusedAndGivesNoEntry(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, _, code := e.lockedPregame()
	_, _, other := e.lockedPregame()
	p := e.user()
	refuse := func(t interface{ Fatalf(string, ...any) }, typed string) {
		err := e.svc.Enter(e.t.Context(), id, p, typed)
		if !errors.Is(err, gameservice.ErrWrongCode) {
			t.Fatalf("entering with %q: %v, want ErrWrongCode", typed, err)
		}
		if strings.Contains(err.Error(), code) {
			t.Fatalf("the error holds the game's code: %v", err)
		}
		if _, err := e.svc.View(e.t.Context(), id, p); !errors.Is(err, gameservice.ErrLocked) {
			t.Fatalf("after entering with %q the game answers %v, want ErrLocked", typed, err)
		}
	}
	for _, typed := range []string{"", "   ", code[:3], code + "A", code + code, code[:2] + "-" + code[2:], anotherCode(code)} {
		refuse(t, typed)
	}
	if other != code {
		refuse(t, other)
	}
	rapid.Check(t, func(rt *rapid.T) {
		typed := rapid.OneOf(
			rapid.StringOfN(rapid.SampledFrom([]rune(privateAlphabet+"abc01io -")), 0, 6, -1),
			rapid.String(),
		).Filter(func(s string) bool {
			// What differs from the code only in white space and case is not
			// another code.
			return !strings.EqualFold(strings.Join(strings.Fields(s), ""), code)
		}).Draw(rt, "typed")
		refuse(rt, typed)
	})
	if n := e.rowsOfGame(id)["game_entries"]; n != 1 {
		t.Errorf("the game has %d entries, want the creator's alone", n)
	}
}

// Who may view a locked game, in every phase.
func TestPrivateWhoMayOpenALockedGameInEveryPhase(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	// A seat alone, with no entry.
	seated := e.seatedWithoutEntry(id)
	entered := e.user()
	e.enter(id, entered, code)
	admin := e.user()
	e.setAdmin(admin, true)
	stranger := e.user()

	check := func(phase string) {
		t.Helper()
		e.requireMayOpen(phase+": the host", id, host)
		e.requireMayOpen(phase+": a seat and no entry", id, seated)
		e.requireMayOpen(phase+": an entry and no seat", id, entered)
		e.requireMayOpen(phase+": an admin", id, admin)
		e.requireShut(phase+": a stranger", id, stranger)
	}
	check("pregame")

	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, seated, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})
	check("bidding")

	// The seat left in a started game, which an AI now plays, is still theirs.
	e.table(id, seated, engine.Leave{})
	check("bidding with a seat played by an AI")
	e.table(id, seated, engine.TakeSeatBack{})
	e.table(id, seated, engine.Leave{})

	storagetest.Advance(t, e.pool, id, time.Now(), func(s engine.State) bool {
		_, ok := s.(engine.TrumpSelection)
		return ok
	})
	check("choosing trump")
	storagetest.Advance(t, e.pool, id, time.Now(), func(s engine.State) bool {
		_, ok := s.(engine.Playing)
		return ok
	})
	check("playing")
	storagetest.Advance(t, e.pool, id, time.Now(), storagetest.Finished)
	check("finished")

	// A finished game's snapshot holds no code, even for someone who sat in it.
	for _, p := range []engine.PlayerID{host, seated, entered, admin} {
		if got := e.view(id, p).JoinCode; got != "" {
			t.Errorf("a finished game shows player %d the code %q", p, got)
		}
	}
}

func TestPrivateOnlyThoseSeatedInAnUnfinishedGameAreShownTheCode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	guest := e.joined(id, code)
	watcher := e.user()
	e.enter(id, watcher, code)
	admin := e.user()
	e.setAdmin(admin, true)

	check := func(phase string, seated, unseated []engine.PlayerID) {
		t.Helper()
		for _, p := range seated {
			if got := e.view(id, p).JoinCode; got != code {
				t.Errorf("%s: seated player %d is shown %q, want %q", phase, p, got, code)
			}
		}
		for _, p := range unseated {
			if got := e.view(id, p).JoinCode; got != "" {
				t.Errorf("%s: player %d, who plays no seat, is shown %q", phase, p, got)
			}
		}
	}
	check("pregame", []engine.PlayerID{host, guest}, []engine.PlayerID{watcher, admin})

	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.SetReady{Ready: true})
	e.table(id, guest, engine.SetReady{Ready: true})
	e.table(id, host, engine.StartGame{})
	check("in play", []engine.PlayerID{host, guest}, []engine.PlayerID{watcher, admin})

	e.table(id, guest, engine.Leave{})
	check("after a leave", []engine.PlayerID{host}, []engine.PlayerID{guest, watcher, admin})
}

func TestPrivateASeatIsNotTakenByOneWhoMayNotOpenTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	for range 3 {
		e.table(id, host, engine.AddAI{AI: ai.Default()})
	}
	stranger := e.user()
	before := e.view(id, host)
	for _, action := range []engine.TableAction{engine.Join{}, engine.TakeAISeat{}} {
		_, err := e.svc.ChangeTable(t.Context(), id, stranger, before.Version, action, time.Now())
		if !errors.Is(err, gameservice.ErrLocked) {
			t.Errorf("%T: %v, want ErrLocked", action, err)
		}
		if err != nil && strings.Contains(err.Error(), code) {
			t.Errorf("%T: the error holds the code: %v", action, err)
		}
	}
	sameGame(t, e.view(id, host), before)
	e.enter(id, stranger, code)
	e.table(id, stranger, engine.TakeAISeat{})
}

// Entering when the game is open to the caller already succeeds, whatever the
// code, and records nothing.
func TestPrivateEnteringAGameAlreadyOpenToTheCallerChangesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	seated := e.seatedWithoutEntry(id)
	admin := e.user()
	e.setAdmin(admin, true)
	entered := e.user()
	e.enter(id, entered, code)

	before := e.view(id, host)
	entries := e.rowsOfGame(id)["game_entries"]
	for _, p := range []engine.PlayerID{host, seated, admin, entered} {
		for _, typed := range []string{"", "wrong", anotherCode(code), code} {
			e.enter(id, p, typed)
		}
	}
	if got := e.rowsOfGame(id)["game_entries"]; got != entries {
		t.Errorf("the game has %d entries, had %d", got, entries)
	}
	sameGame(t, e.view(id, host), before)
	// The admin's entering gave nothing that outlives the role.
	e.setAdmin(admin, false)
	e.requireShut("a former admin", id, admin)

	open, openHost := e.pregame()
	was := e.view(open, openHost)
	for _, typed := range []string{"", "K7M4", "nonsense"} {
		e.enter(open, e.user(), typed)
	}
	sameGame(t, e.view(open, openHost), was)

	for _, typed := range []string{"", code} {
		if err := e.svc.Enter(t.Context(), missingGame, e.user(), typed); !errors.Is(err, storage.ErrNoGame) {
			t.Errorf("entering a game that does not exist with %q: %v, want ErrNoGame", typed, err)
		}
	}
}

func TestPrivateAnEntryLastsForTheLifeOfTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, creator, code := e.lockedPregame()
	guest := e.joined(id, code)
	other := e.joined(id, code)

	// The creator leaves before the start, with others seated.
	e.table(id, creator, engine.Leave{})
	e.requireMayOpen("the creator, after leaving", id, creator)
	if got := e.view(id, creator).JoinCode; got != "" {
		t.Errorf("the creator, with no seat, is shown the code %q", got)
	}
	e.table(id, creator, engine.Join{})

	e.table(id, other, engine.Leave{})
	e.requireMayOpen("a guest, after leaving", id, other)
	e.table(id, other, engine.Join{})
	e.table(id, other, engine.Leave{})
	e.requireMayOpen("the guest who stayed", id, guest)
}

// Every route that deletes a game deletes a locked one and its entries.
func TestPrivateDeletingALockedGameRemovesItsEntries(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	// gone checks that nothing of the game is stored.
	gone := func(t *testing.T, id storage.GameID) {
		t.Helper()
		for table, n := range e.rowsOfGame(id) {
			if n != 0 && table != "admin_audit" {
				t.Errorf("%d rows remain in %s", n, table)
			}
		}
	}
	// setup makes a locked game with an entry besides the creator's.
	setup := func(started bool) (storage.GameID, engine.PlayerID) {
		id, host, code := e.lockedPregame()
		e.enter(id, e.user(), code)
		if started {
			for range 3 {
				e.table(id, host, engine.AddAI{AI: ai.Default()})
			}
			e.table(id, host, engine.SetReady{Ready: true})
			e.table(id, host, engine.StartGame{})
		}
		if n := e.rowsOfGame(id)["game_entries"]; n != 2 {
			t.Fatalf("the game has %d entries before it is deleted, want 2", n)
		}
		return id, host
	}

	for _, started := range []bool{false, true} {
		id, host := setup(started)
		if _, err := e.svc.Delete(t.Context(), id, host, e.view(id, host).Version, time.Now()); err != nil {
			t.Fatalf("the host deleting (started %v): %v", started, err)
		}
		gone(t, id)

		id, host = setup(started)
		admin := e.user()
		e.setAdmin(admin, true)
		if _, err := e.svc.Delete(t.Context(), id, admin, e.view(id, host).Version, time.Now()); err != nil {
			t.Fatalf("an admin deleting (started %v): %v", started, err)
		}
		gone(t, id)

		id, host = setup(started)
		c, err := e.svc.ChangeTable(t.Context(), id, host, e.view(id, host).Version, engine.Leave{}, time.Now())
		if err != nil || !c.Deleted {
			t.Fatalf("the last human leaving (started %v): %+v, %v", started, c, err)
		}
		gone(t, id)
	}
}

func (e *env) removePlayer(id storage.GameID, host, victim engine.PlayerID) {
	e.t.Helper()
	e.table(id, host, engine.RemovePlayer{Player: victim})
}

func TestPrivateRemovingAPlayerChangesTheCodeAndShutsThemOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	victim := e.joined(id, code)
	stays := e.joined(id, code)
	left := e.joined(id, code)
	e.table(id, left, engine.Leave{})
	watcher := e.user()
	e.enter(id, watcher, code)

	// Several removals in turn: each gives a new code of the right form.
	for range 5 {
		e.removePlayer(id, host, victim)
		next := e.view(id, host).JoinCode
		requireCodeForm(t, next)
		if next == code {
			t.Fatalf("the code %q did not change with a removal", code)
		}
		e.requireShut("the removed person", id, victim)
		_, err := e.svc.ChangeTable(t.Context(), id, victim, e.view(id, host).Version, engine.Join{}, time.Now())
		if !errors.Is(err, gameservice.ErrLocked) {
			t.Fatalf("the removed person joining: %v, want ErrLocked", err)
		}
		if err := e.svc.Enter(t.Context(), id, victim, code); !errors.Is(err, gameservice.ErrWrongCode) {
			t.Fatalf("the removed person giving the old code: %v, want ErrWrongCode", err)
		}
		e.requireShut("the removed person after the old code", id, victim)

		// Everyone else's entry stands.
		e.requireMayOpen("a seated guest", id, stays)
		e.requireMayOpen("a person who left", id, left)
		e.requireMayOpen("a person who only entered", id, watcher)
		for _, p := range []engine.PlayerID{host, stays} {
			if got := e.view(id, p).JoinCode; got != next {
				t.Errorf("seated player %d is shown %q, want the new code %q", p, got, next)
			}
		}

		code = next
		e.enter(id, victim, code)
		e.table(id, victim, engine.Join{})
	}
}

// A person seated with no entry is removed like any other.
func TestPrivateRemovingAPlayerWithNoEntryChangesTheCode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	victim := e.seatedWithoutEntry(id)
	e.removePlayer(id, host, victim)
	if got := e.view(id, host).JoinCode; got == code {
		t.Errorf("the code %q did not change", code)
	}
	e.requireShut("the removed person", id, victim)
}

func TestPrivateARemovedAdminMayStillOpenTheGame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	admin := e.joined(id, code)
	e.setAdmin(admin, true)
	e.removePlayer(id, host, admin)
	next := e.view(id, host).JoinCode
	if next == code {
		t.Errorf("the code %q did not change", code)
	}
	e.requireMayOpen("a removed admin", id, admin)
	e.enter(id, admin, code)
	e.table(id, admin, engine.Join{})
}

// The removal, the new code and the loss of the entry are one transaction:
// when either write fails, none of it stands.
func TestPrivateARemovalThatFailsPartWayChangesNothing(t *testing.T) {
	t.Parallel()
	for name, trigger := range map[string]string{
		"the entry cannot be deleted":    "BEFORE DELETE ON game_entries",
		"the game's version cannot move": "BEFORE UPDATE OF version ON games",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			id, host, code := e.lockedPregame()
			victim := e.joined(id, code)
			before := e.view(id, host)
			e.ownerExec(
				`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS
				 $$ BEGIN RAISE EXCEPTION 'refused'; END $$`,
				"CREATE TRIGGER refuse "+trigger+" FOR EACH ROW EXECUTE FUNCTION refuse()",
			)
			_, err := e.svc.ChangeTable(t.Context(), id, host, before.Version, engine.RemovePlayer{Player: victim}, time.Now())
			if err == nil {
				t.Fatal("the removal succeeded though it could not be stored")
			}
			if strings.Contains(err.Error(), code) {
				t.Errorf("the error holds the code: %v", err)
			}
			sameGame(t, e.view(id, host), before)
			if n := e.rowsOfGame(id)["game_entries"]; n != 2 {
				t.Errorf("the game has %d entries, want the creator's and the guest's", n)
			}
		})
	}
}

// Only a removal changes the code.
func TestPrivateNothingButARemovalChangesTheCode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host, code := e.lockedPregame()
	same := func(what string) {
		t.Helper()
		if got := e.view(id, host).JoinCode; got != code {
			t.Fatalf("%s changed the code from %q to %q", what, code, got)
		}
	}

	guest := e.joined(id, code)
	same("a join")
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	same("adding an AI player")
	e.table(id, host, engine.ChangeAI{Seat: 2, AI: engine.AI{Personality: ai.Random, Difficulty: ai.Weak}})
	same("changing an AI player")
	e.table(id, host, engine.RemoveAI{Seat: 2})
	same("removing an AI player")
	e.table(id, guest, engine.Leave{})
	same("a leave")
	e.table(id, guest, engine.Join{})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	e.table(id, host, engine.AddAI{AI: ai.Default()})
	taker := e.user()
	e.enter(id, taker, code)
	e.table(id, taker, engine.TakeAISeat{})
	same("taking an AI player's seat")
	if _, err := e.svc.Rename(t.Context(), id, host, e.view(id, host).Version, "another name"); err != nil {
		t.Fatal(err)
	}
	same("a rename")

	// Removals that are refused.
	unseated := e.user()
	e.enter(id, unseated, code)
	for what, try := range map[string]struct {
		by, victim engine.PlayerID
		stale      int64
	}{
		"by one who is not the host": {by: guest, victim: taker},
		"of the host":                {by: host, victim: host},
		"of a person with no seat":   {by: host, victim: unseated},
		"at a stale version":         {by: host, victim: guest, stale: 1},
	} {
		version := e.view(id, host).Version - try.stale
		if _, err := e.svc.ChangeTable(t.Context(), id, try.by, version, engine.RemovePlayer{Player: try.victim}, time.Now()); err == nil {
			t.Fatalf("a removal %s succeeded", what)
		}
		same("a refused removal " + what)
		e.requireMayOpen("after a refused removal "+what, id, try.victim)
	}
	e.requireMayOpen("the person with no seat", id, unseated)

	for _, p := range []engine.PlayerID{host, guest, taker} {
		e.table(id, p, engine.SetReady{Ready: true})
	}
	e.table(id, host, engine.StartGame{})
	same("the start")
	if _, err := e.svc.ChangeTable(t.Context(), id, host, e.view(id, host).Version, engine.RemovePlayer{Player: guest}, time.Now()); err == nil {
		t.Fatal("a player was removed from a started game")
	}
	same("a removal refused in a started game")
	e.table(id, guest, engine.Leave{})
	same("a leave of a started game")
	e.table(id, guest, engine.TakeSeatBack{})
	same("taking a seat back")
}

func TestPrivateRemovingFromAGameNotLockedGivesItNoCode(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id, host := e.pregame()
	guest := e.user()
	e.table(id, guest, engine.Join{})
	e.removePlayer(id, host, guest)
	if got := e.view(id, host).JoinCode; got != "" {
		t.Errorf("the game was given the code %q", got)
	}
	var stored *string
	if err := e.pool.QueryRow(t.Context(), "SELECT join_code FROM games WHERE id = $1", int64(id)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Errorf("the game stores the code %q", *stored)
	}
	e.requireMayOpen("the removed person", id, guest)
	e.table(id, guest, engine.Join{})
}

func TestPrivateTheLobbySaysWhichGamesAreLocked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	locked, _, _ := e.lockedPregame()
	open, _ := e.pregame()
	listed, err := e.svc.LobbyGames(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[storage.GameID]bool{}
	for _, g := range listed {
		got[g.ID] = g.Locked
	}
	if len(got) != 2 || !got[locked] || got[open] {
		t.Errorf("the lobby lists %v, want game %d locked and game %d not", got, locked, open)
	}
}
