package openstreams_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/openstreams"
	"github.com/robpatriot/nommie/internal/storage"
)

// Every test that runs a list runs inside a synctest bubble, so the minutes it
// waits pass at once and nothing waits on real time.

const (
	// The package's intervals, written out here and not taken from it, so that
	// a change to one fails a test.
	every     = 5 * time.Minute
	retry     = 10 * time.Second
	limit     = 3 * time.Second
	justUnder = time.Millisecond

	// roomy is a limit no test below reaches unless it means to.
	roomy = 1000
)

var errDown = errors.New("the database is down")

func hash(name string) storage.TokenHash { return sha256.Sum256([]byte(name)) }

// ---- fakes ----

type query struct {
	sessions []storage.TokenHash
	at       time.Time
	now      time.Time
}

type fakeSessions struct {
	mu      sync.Mutex
	ended   map[storage.TokenHash]bool
	queries []query
	// hook runs during a query, with its number from 1. When handled is true
	// its answer is the query's. It may block.
	hook func(ctx context.Context, n int) (handled bool, ended []storage.TokenHash, err error)
}

func (f *fakeSessions) Ended(ctx context.Context, sessions []storage.TokenHash, now time.Time) ([]storage.TokenHash, error) {
	f.mu.Lock()
	f.queries = append(f.queries, query{sessions: slices.Clone(sessions), at: time.Now(), now: now})
	n := len(f.queries)
	hook := f.hook
	// The answer is what was so when the query began.
	var ended []storage.TokenHash
	for _, s := range sessions {
		if f.ended[s] {
			ended = append(ended, s)
		}
	}
	f.mu.Unlock()
	if hook != nil {
		if handled, e, err := hook(ctx, n); handled {
			return e, err
		}
	}
	return ended, nil
}

func (f *fakeSessions) end(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ended == nil {
		f.ended = map[storage.TokenHash]bool{}
	}
	for _, name := range names {
		f.ended[hash(name)] = true
	}
}

func (f *fakeSessions) setHook(hook func(context.Context, int) (bool, []storage.TokenHash, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hook = hook
}

func (f *fakeSessions) made() []query {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.queries)
}

type fakeEnds struct {
	woken chan struct{}
	mu    sync.Mutex
	users []engine.PlayerID
	all   bool
}

func (e *fakeEnds) WatchSessions() (<-chan struct{}, func() ([]engine.PlayerID, bool), func()) {
	take := func() ([]engine.PlayerID, bool) {
		e.mu.Lock()
		defer e.mu.Unlock()
		users, all := e.users, e.all
		e.users, e.all = nil, false
		return users, all
	}
	return e.woken, take, func() {}
}

func (e *fakeEnds) wake() {
	select {
	case e.woken <- struct{}{}:
	default:
	}
}

func (e *fakeEnds) announce(users ...engine.PlayerID) {
	e.mu.Lock()
	e.users = append(e.users, users...)
	e.mu.Unlock()
	e.wake()
}

// reconnect is the listener connecting again: news may have been missed.
func (e *fakeEnds) reconnect() {
	e.mu.Lock()
	e.all = true
	e.mu.Unlock()
	e.wake()
}

type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logs) errorLines() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Count(l.buf.Bytes(), []byte("level=ERROR"))
}

// ---- the list under test ----

type rig struct {
	t        *testing.T
	sessions *fakeSessions
	ends     *fakeEnds
	log      *logs
	list     *openstreams.List
	cancel   context.CancelFunc
	done     chan struct{}
}

// start makes a list and runs it, inside the caller's bubble.
func start(t *testing.T) *rig {
	t.Helper()
	r := &rig{
		t:        t,
		sessions: &fakeSessions{},
		ends:     &fakeEnds{woken: make(chan struct{}, 1)},
		log:      &logs{},
		done:     make(chan struct{}),
	}
	r.list = openstreams.New(r.sessions, r.ends, slog.New(slog.NewTextHandler(r.log, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() {
		defer close(r.done)
		r.list.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-r.done
	})
	synctest.Wait()
	return r
}

type stream struct {
	ctx   context.Context
	leave func()
}

// open puts a stream on the list and lets the list do what follows from it.
func (r *rig) open(user engine.PlayerID, session string) stream {
	r.t.Helper()
	s := r.openNoWait(user, session)
	synctest.Wait()
	return s
}

func (r *rig) openNoWait(user engine.PlayerID, session string) stream {
	r.t.Helper()
	ctx, leave, err := r.list.Open(r.t.Context(), openstreams.Stream{User: user, Session: hash(session), Address: "a"}, roomy, roomy)
	if err != nil {
		r.t.Fatalf("Open(%d, %s): %v", user, session, err)
	}
	return stream{ctx: ctx, leave: leave}
}

func (r *rig) announce(users ...engine.PlayerID) {
	r.ends.announce(users...)
	synctest.Wait()
}

// pass lets the time go by and everything due in it happen.
func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func requireEnded(t *testing.T, name string, s stream) {
	t.Helper()
	if s.ctx.Err() == nil {
		t.Errorf("%s goes on, want it ended", name)
		return
	}
	if cause := context.Cause(s.ctx); !errors.Is(cause, openstreams.ErrSessionEnded) {
		t.Errorf("%s ended with the cause %v, want ErrSessionEnded", name, cause)
	}
}

func requireOpen(t *testing.T, name string, s stream) {
	t.Helper()
	if s.ctx.Err() != nil {
		t.Errorf("%s was ended (cause %v), want it to go on", name, context.Cause(s.ctx))
	}
}

// requireQueried requires that the query was for exactly these sessions.
func requireQueried(t *testing.T, q query, names ...string) {
	t.Helper()
	want := make([]string, len(names))
	for i, name := range names {
		want[i] = fmt.Sprintf("%x", hash(name))
	}
	got := make([]string, len(q.sessions))
	for i, s := range q.sessions {
		got[i] = fmt.Sprintf("%x", s)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the query was for %d sessions %v, want those of %v", len(got), got, names)
	}
}

func requireQueries(t *testing.T, r *rig, n int) []query {
	t.Helper()
	made := r.sessions.made()
	if len(made) != n {
		t.Fatalf("%d queries made, want %d", len(made), n)
	}
	return made
}

// ---- the limits ----

func quietList() *openstreams.List {
	return openstreams.New(&fakeSessions{}, &fakeEnds{woken: make(chan struct{}, 1)},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// Under any run of opening and leaving, a stream is refused exactly when its
// user or else its address holds as many as it may, counting those open alone.
func TestLimitsCountTheStreamsThatAreOpen(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		list := quietList()
		perUser := rapid.IntRange(1, 4).Draw(rt, "perUser")
		perAddress := rapid.IntRange(1, 6).Draw(rt, "perAddress")
		type held struct {
			s     openstreams.Stream
			leave func()
		}
		var open []held
		rt.Repeat(map[string]func(*rapid.T){
			"open": func(rt *rapid.T) {
				s := openstreams.Stream{
					User:    engine.PlayerID(rapid.IntRange(1, 3).Draw(rt, "user")),
					Session: hash(rapid.SampledFrom([]string{"x", "y", "z"}).Draw(rt, "session")),
					Address: rapid.SampledFrom([]string{"a", "b"}).Draw(rt, "address"),
				}
				users, addresses := 0, 0
				for _, h := range open {
					if h.s.User == s.User {
						users++
					}
					if h.s.Address == s.Address {
						addresses++
					}
				}
				var want error
				switch {
				case users >= perUser:
					want = openstreams.ErrUserFull
				case addresses >= perAddress:
					want = openstreams.ErrAddressFull
				}
				_, leave, err := list.Open(context.Background(), s, perUser, perAddress)
				if !errors.Is(err, want) {
					rt.Fatalf("Open with %d of the user's and %d of the address's open: error = %v, want %v",
						users, addresses, err, want)
				}
				if err == nil {
					open = append(open, held{s: s, leave: leave})
				}
			},
			"leave": func(rt *rapid.T) {
				if len(open) == 0 {
					rt.Skip("nothing open")
				}
				i := rapid.IntRange(0, len(open)-1).Draw(rt, "which")
				open[i].leave()
				open = slices.Delete(open, i, i+1)
			},
		})
	})
}

func TestPlacesAreFreeAfterAStreamEndedWithItsSessionLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		s := openstreams.Stream{User: 1, Session: hash("s"), Address: "a"}
		ctx, leave, err := r.list.Open(t.Context(), s, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		r.sessions.end("s")
		r.announce(1)
		requireEnded(t, "the stream", stream{ctx: ctx})
		leave()
		s.Session = hash("new")
		if _, _, err := r.list.Open(t.Context(), s, 1, 1); err != nil {
			t.Errorf("opening after the ended stream left: %v", err)
		}
	})
}

// ---- ending streams ----

// Users announced together are looked at in one query, and every stream of each
// ended session ends, at once, and no other does.
func TestAnAnnouncedEndEndsEveryStreamOfTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		gone := []stream{r.open(1, "gone"), r.open(1, "gone"), r.open(1, "gone"),
			r.open(2, "also gone"), r.open(2, "also gone")}
		same := r.open(1, "same person")
		other := r.open(3, "another person")
		before := len(r.sessions.made())

		r.sessions.end("gone", "also gone")
		r.announce(1, 2)

		for i, s := range gone {
			requireEnded(t, fmt.Sprint("stream ", i, " of the ended sessions"), s)
		}
		requireOpen(t, "another session of an announced person", same)
		requireOpen(t, "a third person's session", other)
		made := requireQueries(t, r, before+1)
		requireQueried(t, made[before], "gone", "also gone", "same person")
	})
}

// A session that ended before the stream was listed is found as the stream
// joins, with nothing announced and no time passed, whether or not the session
// is on the list already.
func TestASessionIsLookedAtAsItsStreamJoins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		valid := r.open(1, "valid")
		r.sessions.end("gone")
		s := r.open(1, "gone")
		requireEnded(t, "the stream of a session already ended", s)
		requireOpen(t, "another stream", valid)

		first := r.open(1, "listed")
		r.sessions.end("listed")
		second := r.open(1, "listed")
		requireEnded(t, "the stream that joined a listed session", second)
		requireEnded(t, "the stream already listed", first)
		requireOpen(t, "another stream", valid)
	})
}

func TestAReconnectLooksAtEverySessionAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		a, b, c := r.open(1, "a"), r.open(2, "b"), r.open(3, "c")
		before := len(r.sessions.made())
		began := time.Now()
		r.sessions.end("a", "c")
		r.ends.reconnect()
		synctest.Wait()
		requireEnded(t, "a", a)
		requireOpen(t, "b", b)
		requireEnded(t, "c", c)
		made := requireQueries(t, r, before+1)
		requireQueried(t, made[before], "a", "b", "c")
		if waited := time.Since(began); waited != 0 {
			t.Errorf("waited %v, want none", waited)
		}
	})
}

// Each timed check looks at every session on the list in one query, which judges
// by the time it is made.
func TestWithNoAnnouncementAStreamEndsAtTheNextTimedCheckAndNotBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		gone, later, kept := r.open(1, "gone"), r.open(1, "later"), r.open(2, "kept")
		joins := len(r.sessions.made())
		requireTimedCheck := func(n int, s stream, names ...string) {
			t.Helper()
			pass(every - justUnder)
			requireOpen(t, "the stream before its timed check", s)
			requireQueries(t, r, joins+n-1)

			pass(justUnder)
			requireEnded(t, "the stream at its timed check", s)
			requireOpen(t, "the stream of a valid session", kept)
			q := requireQueries(t, r, joins+n)[joins+n-1]
			requireQueried(t, q, names...)
			if !q.now.Equal(q.at) {
				t.Errorf("the query judges at %v, made at %v", q.now, q.at)
			}
		}

		r.sessions.end("gone")
		requireTimedCheck(1, gone, "gone", "later", "kept")
		gone.leave()

		r.sessions.end("later")
		requireTimedCheck(2, later, "later", "kept")
	})
}

func TestAnEmptyListMakesNoQuery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		pass(3 * every)
		r.ends.reconnect()
		r.announce(1)
		requireQueries(t, r, 0)

		a, b := r.open(1, "a"), r.open(2, "b")
		a.leave()
		b.leave()
		before := len(r.sessions.made())
		pass(3 * every)
		r.ends.reconnect()
		r.announce(1, 2)
		requireQueries(t, r, before)
	})
}

func TestASessionWithNoStreamLeftIsNotLookedAt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		r.open(1, "stays")
		leaver := r.open(1, "goes")
		one := r.open(2, "two streams")
		r.open(2, "two streams")
		leaver.leave()
		one.leave()
		before := len(r.sessions.made())
		pass(every)
		made := requireQueries(t, r, before+1)
		requireQueried(t, made[before], "stays", "two streams")
	})
}

// ---- checks that fail ----

// An error ends nothing, and the same sessions are looked at again
// every ten seconds until a check succeeds.
func TestAFailedCheckEndsNothingAndIsMadeAgainEveryTenSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		a, b := r.open(1, "a"), r.open(1, "b")
		joins := len(r.sessions.made())
		r.sessions.end("a")
		const failures = 4
		r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
			if n <= joins+failures {
				// What comes beside an error is no answer.
				return true, []storage.TokenHash{hash("a"), hash("b")}, errDown
			}
			return false, nil, nil
		})

		r.announce(1)
		requireQueries(t, r, joins+1)
		for i := 1; i <= failures; i++ {
			requireOpen(t, "a, after a failed check", a)
			requireOpen(t, "b, after a failed check", b)
			pass(retry - justUnder)
			requireQueries(t, r, joins+i)
			pass(justUnder)
			made := requireQueries(t, r, joins+i+1)
			requireQueried(t, made[len(made)-1], "a", "b")
		}
		requireEnded(t, "a, after a check that succeeded", a)
		requireOpen(t, "b", b)

		a.leave()
		pass(3 * retry)
		requireQueries(t, r, joins+failures+1)
	})
}

func TestACheckWithNoAnswerInThreeSecondsEndsNothingAndIsMadeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		s := r.open(1, "s")
		joins := len(r.sessions.made())
		r.sessions.end("s")
		var gaveUp time.Time
		r.sessions.setHook(func(ctx context.Context, n int) (bool, []storage.TokenHash, error) {
			if n != joins+1 {
				return false, nil, nil
			}
			<-ctx.Done()
			gaveUp = time.Now()
			return true, nil, ctx.Err()
		})
		began := time.Now()
		r.announce(1)

		pass(limit)
		if got := gaveUp.Sub(began); got != limit {
			t.Fatalf("the query was given up after %v, want %v", got, limit)
		}
		requireOpen(t, "the stream after the check gave up", s)

		pass(retry - justUnder)
		requireQueries(t, r, joins+1)
		requireOpen(t, "the stream before the retry", s)
		pass(justUnder)
		requireQueries(t, r, joins+2)
		requireEnded(t, "the stream after the retry", s)
	})
}

// Other sessions are not held up by one waiting to be looked at again.
func TestAFailedCheckLeavesOtherSessionsUnaffected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		a, b := r.open(1, "a"), r.open(2, "b")
		joins := len(r.sessions.made())
		r.sessions.end("a", "b")
		r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
			return n == joins+1, nil, errDown
		})
		r.announce(1)
		pass(retry / 2)
		r.announce(2)
		requireEnded(t, "another user's stream, announced during the wait", b)
		requireOpen(t, "the stream awaiting its retry", a)
		made := requireQueries(t, r, joins+2)
		requireQueried(t, made[joins+1], "b")

		// The other's check did not put off the retry.
		pass(retry / 2)
		requireEnded(t, "the stream after its retry", a)
	})
}

func TestNoRetryForStreamsThatHaveLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		r.sessions.setHook(func(context.Context, int) (bool, []storage.TokenHash, error) {
			return true, nil, errDown
		})
		s := r.open(1, "s")
		s.leave()
		before := len(r.sessions.made())
		pass(3 * every)
		requireQueries(t, r, before)
	})
}

func TestAPanicInACheckIsLoggedAndTheListGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
			if n == 1 {
				panic("the check failed badly")
			}
			return false, nil, nil
		})
		first := r.open(1, "first")
		if r.log.errorLines() == 0 {
			t.Error("the panic was not logged as an error")
		}
		requireOpen(t, "the stream whose check panicked", first)

		r.sessions.end("later")
		later := r.open(2, "later")
		requireEnded(t, "a stream that joined after the panic", later)

		r.sessions.end("first")
		r.announce(1)
		requireEnded(t, "the stream whose check panicked, once announced", first)
	})
}

// ---- news during a query ----

// An end announced while a check's query is in progress is looked at once that
// query has answered.
func TestAnEndAnnouncedDuringAQueryIsNotLost(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fails bool
	}{
		{"a query that succeeds", false},
		{"a query that fails", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := start(t)
				s := r.open(1, "s")
				joins := len(r.sessions.made())
				release := make(chan struct{})
				r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
					if n != joins+1 {
						return false, nil, nil
					}
					<-release
					if tc.fails {
						return true, nil, errDown
					}
					return false, nil, nil
				})
				began := time.Now()
				r.announce(1) // its query answers that the session is valid
				requireQueries(t, r, joins+1)

				r.sessions.end("s")
				r.announce(1)
				requireOpen(t, "the stream while the query is out", s)
				close(release)
				synctest.Wait()
				requireEnded(t, "the stream", s)
				if waited := time.Since(began); waited != 0 {
					t.Errorf("waited %v, want none", waited)
				}
			})
		})
	}
}

// Streams that join while a query is out do not wait for it to open. Once it has
// answered, well or not, their sessions are looked at in one query they share,
// at once: also the session it was looking at, which may have ended since.
func TestStreamsThatJoinDuringAQueryShareTheNext(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fails bool
		join  []string
	}{
		{"the same session", false, []string{"first"}},
		{"the same session, during a query that fails", true, []string{"first"}},
		{"other sessions", false, []string{"a", "b", "c"}},
		{"other sessions, during a query that fails", true, []string{"a", "b", "c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := start(t)
				release := make(chan struct{})
				r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
					if n != 1 {
						return false, nil, nil
					}
					<-release
					if tc.fails {
						return true, nil, errDown
					}
					return false, nil, nil
				})
				first := r.open(1, "first") // its query answers that the session is valid

				var joined []stream
				for _, name := range tc.join {
					r.sessions.end(name)
					// No query runs under the list's lock, so opening does not wait.
					joined = append(joined, r.openNoWait(1, name))
				}
				close(release)
				synctest.Wait()

				for _, s := range joined {
					requireEnded(t, "a stream that joined during a query", s)
				}
				if slices.Contains(tc.join, "first") {
					requireEnded(t, "the stream already listed", first)
				} else {
					requireOpen(t, "the stream already listed", first)
				}
				made := requireQueries(t, r, 2)
				requireQueried(t, made[1], tc.join...)
			})
		})
	}
}

// A stream that leaves while its session's check is out does not keep the other
// sessions of that check from being ended, or looked at again.
func TestAStreamThatLeavesDuringACheckDoesNotHoldUpTheOthers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fails bool
	}{
		{"a check that fails", true},
		{"a check that finds both sessions ended", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := start(t)
				a, b := r.open(1, "a"), r.open(1, "b")
				joins := len(r.sessions.made())
				release := make(chan struct{})
				r.sessions.setHook(func(_ context.Context, n int) (bool, []storage.TokenHash, error) {
					if n != joins+1 {
						return false, nil, nil
					}
					<-release
					if tc.fails {
						return true, nil, errDown
					}
					return false, nil, nil
				})
				r.sessions.end("a", "b")
				r.announce(1)
				out := requireQueries(t, r, joins+1)[joins]
				requireQueried(t, out, "a", "b")

				// The order of a query varies, and the one that leaves must come
				// first, ahead of the other.
				leaver, other, otherName := a, b, "b"
				if out.sessions[0] == hash("b") {
					leaver, other, otherName = b, a, "a"
				}
				leaver.leave()
				close(release)
				synctest.Wait()

				if tc.fails {
					requireOpen(t, "the other stream, after the failed check", other)
					pass(retry - justUnder)
					requireQueries(t, r, joins+1)
					requireOpen(t, "the other stream before the retry", other)
					pass(justUnder)
					made := requireQueries(t, r, joins+2)
					requireQueried(t, made[joins+1], otherName)
				}
				requireEnded(t, "the other stream", other)
			})
		})
	}
}

// ---- stopping ----

func TestRunReturnsWhenItsContextEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		s := r.open(1, "s")
		began := time.Now()
		r.cancel()
		<-r.done
		if waited := time.Since(began); waited != 0 {
			t.Errorf("Run took %v to return", waited)
		}
		requireOpen(t, "a stream, when the list stops", s)
	})
}

func TestRunReturnsWhenItsContextEndsDuringAQuery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		r.sessions.setHook(func(ctx context.Context, _ int) (bool, []storage.TokenHash, error) {
			<-ctx.Done()
			return true, nil, ctx.Err()
		})
		s := r.open(1, "s")
		began := time.Now()
		r.cancel()
		<-r.done
		if waited := time.Since(began); waited != 0 {
			t.Errorf("Run took %v to return", waited)
		}
		requireOpen(t, "a stream, when the list stops", s)
	})
}

// Streams come and go while ends are announced; run for the race detector, and
// every stream whose session ended is ended.
func TestManyStreamsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := start(t)
		r.sessions.end("ended")
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				user := engine.PlayerID(i%3 + 1)
				name := "valid"
				if i%2 == 0 {
					name = "ended"
				}
				ctx, leave, err := r.list.Open(t.Context(), openstreams.Stream{
					User: user, Session: hash(name), Address: "a",
				}, roomy, roomy)
				if err != nil {
					t.Error(err)
					return
				}
				defer leave()
				r.ends.announce(user)
				if name == "ended" {
					<-ctx.Done()
					if !errors.Is(context.Cause(ctx), openstreams.ErrSessionEnded) {
						t.Errorf("cause = %v", context.Cause(ctx))
					}
				}
			})
		}
		wg.Wait()
		synctest.Wait()
		before := len(r.sessions.made())
		pass(every)
		requireQueries(t, r, before)
	})
}
