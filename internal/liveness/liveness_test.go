package liveness_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/liveness"
)

// Every test that reads runs inside a synctest bubble, so the three seconds of
// a read pass at once and nothing waits on real time.

const (
	// The time a read has, written out here and not taken from the package.
	readLimit = 3 * time.Second
	justUnder = time.Millisecond
)

// gate is a query that runs until the test lets it go. It ignores its context,
// so a read of it holds its permit for as long as the test likes.
type gate struct {
	mu      sync.Mutex
	running int
	most    int
	started int
	// let lets one query go for each value sent, and every one when closed.
	let  chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

func newGate() *gate { return &gate{let: make(chan struct{})} }

func (g *gate) pass() {
	g.mu.Lock()
	g.running++
	g.started++
	g.most = max(g.most, g.running)
	g.mu.Unlock()
	<-g.let
	g.mu.Lock()
	g.running--
	g.mu.Unlock()
}

func (g *gate) counts() (running, most, started int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.running, g.most, g.started
}

// hold starts n reads that stay in their queries.
func (g *gate) hold(permits *liveness.Permits, n int) {
	for range n {
		g.wg.Go(func() {
			_, _ = liveness.Read(context.Background(), permits, func(context.Context) (struct{}, error) {
				g.pass()
				return struct{}{}, nil
			})
		})
	}
	synctest.Wait()
}

// end lets every query go and waits for the reads.
func (g *gate) end() {
	g.once.Do(func() { close(g.let) })
	g.wg.Wait()
}

// canRunAtOnce says what is wrong if n reads cannot all be in their queries at
// one moment.
func canRunAtOnce(permits *liveness.Permits, n int) string {
	g := newGate()
	defer g.end()
	g.hold(permits, n)
	if running, _, _ := g.counts(); running != n {
		return fmt.Sprintf("%d of %d reads run at once", running, n)
	}
	return ""
}

// result is what one read gave, and how long after it began.
type result struct {
	value int
	err   error
	took  time.Duration
}

// begin starts a read and returns where its result arrives.
func begin(ctx context.Context, permits *liveness.Permits, query func(context.Context) (int, error)) <-chan result {
	out := make(chan result, 1)
	start := time.Now()
	go func() {
		value, err := liveness.Read(ctx, permits, query)
		out <- result{value, err, time.Since(start)}
	}()
	return out
}

func arrived(out <-chan result) (result, bool) {
	select {
	case r := <-out:
		return r, true
	default:
		return result{}, false
	}
}

func pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// Criterion 1: with more reads than permits, no more queries than permits run
// at once, and every read finishes once the queries are let go.
func TestNoMoreQueriesRunAtOnceThanThereArePermits(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(rt, "permits")
		reads := n + rapid.IntRange(1, 12).Draw(rt, "reads beyond the permits")

		problem := ""
		synctest.Test(t, func(t *testing.T) {
			permits := liveness.NewPermits(n)
			g := newGate()
			defer g.end()

			values := make([]int, reads)
			errs := make([]error, reads)
			for i := range reads {
				g.wg.Go(func() {
					values[i], errs[i] = liveness.Read(context.Background(), permits, func(context.Context) (int, error) {
						g.pass()
						return i, nil
					})
				})
			}
			synctest.Wait()

			for released := range reads {
				running, most, _ := g.counts()
				if most > n {
					problem = fmt.Sprintf("%d queries ran at once with %d permits", most, n)
					return
				}
				if running == 0 {
					problem = fmt.Sprintf("no query runs after %d of %d were let go", released, reads)
					return
				}
				g.let <- struct{}{}
				synctest.Wait()
			}
			g.wg.Wait()

			if _, most, started := g.counts(); most > n || started != reads {
				problem = fmt.Sprintf("%d queries at once with %d permits, %d of %d run", most, n, started, reads)
				return
			}
			for i := range reads {
				if errs[i] != nil || values[i] != i {
					problem = fmt.Sprintf("read %d gave %d, %v", i, values[i], errs[i])
					return
				}
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}

// Criterion 2: a permit comes back when a query returns a value, returns an
// error or panics.
func TestAPermitComesBackHoweverTheQueryEnds(t *testing.T) {
	t.Parallel()
	const (
		returns = iota
		fails
		panics
	)
	boom := errors.New("the query failed")
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(rt, "permits")
		var each []int
		for range n {
			each = append(each, returns, fails, panics)
		}
		order := rapid.Permutation(each).Draw(rt, "order")

		problem := ""
		synctest.Test(t, func(t *testing.T) {
			permits := liveness.NewPermits(n)
			for i, kind := range order {
				var (
					value int
					err   error
				)
				func() {
					defer func() { _ = recover() }()
					value, err = liveness.Read(context.Background(), permits, func(context.Context) (int, error) {
						switch kind {
						case fails:
							return 0, boom
						case panics:
							panic("the query panicked")
						}
						return i, nil
					})
				}()
				if kind == returns && (err != nil || value != i) {
					problem = fmt.Sprintf("read %d gave %d, %v; want %d", i, value, err, i)
					return
				}
				if kind == fails && (!errors.Is(err, boom) || errors.Is(err, liveness.ErrReadTimeout)) {
					problem = fmt.Sprintf("read %d gave %v, want the query's error", i, err)
					return
				}
			}
			problem = canRunAtOnce(permits, n)
		})
		if problem != "" {
			rt.Fatalf("after reads ending in the order %v: %s", order, problem)
		}
	})
}

// Criterion 3: a read that spends its whole time waiting for a permit fails
// with ErrReadTimeout and never calls its query.
func TestAReadThatNeverGetsAPermitTimesOutWithoutItsQuery(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 3} {
		t.Run(fmt.Sprint(n, " permits"), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				permits := liveness.NewPermits(n)
				g := newGate()
				defer g.end()
				g.hold(permits, n)

				called := false
				out := begin(context.Background(), permits, func(context.Context) (int, error) {
					called = true
					return 1, nil
				})
				pass(readLimit - justUnder)
				if r, ok := arrived(out); ok {
					t.Fatalf("the read ended after %v with %v, want it to wait %v", r.took, r.err, readLimit)
				}
				pass(justUnder)
				r, ok := arrived(out)
				if !ok {
					t.Fatalf("the read still waits after %v", readLimit)
				}
				if !errors.Is(r.err, liveness.ErrReadTimeout) {
					t.Errorf("the read failed with %v, want ErrReadTimeout", r.err)
				}

				g.end()
				synctest.Wait()
				if called {
					t.Error("the query was called")
				}
				if problem := canRunAtOnce(permits, n); problem != "" {
					t.Error(problem)
				}
			})
		})
	}
}

// Criterion 3: the three seconds cover the wait for a permit and the query
// together.
func TestTheWaitAndTheQueryShareTheReadsTime(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(rt, "permits")
		wait := time.Duration(rapid.IntRange(0, 2999).Draw(rt, "wait in ms")) * time.Millisecond
		// A query that would end at the very instant the time does is left
		// out: which comes first is not said.
		takes := time.Duration(rapid.IntRange(1, 6000).Filter(func(ms int) bool {
			return time.Duration(ms)*time.Millisecond+wait != readLimit
		}).Draw(rt, "query in ms")) * time.Millisecond

		problem := ""
		synctest.Test(t, func(t *testing.T) {
			permits := liveness.NewPermits(n)
			g := newGate()
			defer g.end()
			g.hold(permits, n)

			out := begin(context.Background(), permits, func(ctx context.Context) (int, error) {
				select {
				case <-time.After(takes):
					return 7, nil
				case <-ctx.Done():
					return 0, ctx.Err()
				}
			})
			pass(wait)
			g.let <- struct{}{}
			r := <-out

			if wait+takes < readLimit {
				if r.err != nil || r.value != 7 || r.took != wait+takes {
					problem = fmt.Sprintf("gave %d, %v after %v; want 7 after %v", r.value, r.err, r.took, wait+takes)
				}
				return
			}
			if !errors.Is(r.err, liveness.ErrReadTimeout) || r.took != readLimit {
				problem = fmt.Sprintf("gave %v after %v; want ErrReadTimeout after %v", r.err, r.took, readLimit)
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}

// Criterion 4: a caller whose context ends while its read waits for a permit
// gets that context's error, and the query is never called.
func TestACallerThatLeavesWhileWaitingGetsItsOwnError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// context returns one that ends after the duration, and what ends it
		// if the passing of time does not.
		context func(time.Duration) (context.Context, context.CancelFunc, func())
		want    error
	}{
		{"cancelled", func(time.Duration) (context.Context, context.CancelFunc, func()) {
			ctx, cancel := context.WithCancel(context.Background())
			return ctx, cancel, cancel
		}, context.Canceled},
		{"its deadline", func(d time.Duration) (context.Context, context.CancelFunc, func()) {
			ctx, cancel := context.WithTimeout(context.Background(), d)
			return ctx, cancel, func() {}
		}, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rapid.Check(t, func(rt *rapid.T) {
				n := rapid.IntRange(1, 4).Draw(rt, "permits")
				after := time.Duration(rapid.IntRange(1, 2999).Draw(rt, "ends after ms")) * time.Millisecond

				problem := ""
				synctest.Test(t, func(t *testing.T) {
					permits := liveness.NewPermits(n)
					g := newGate()
					defer g.end()
					g.hold(permits, n)

					ctx, cancel, end := tc.context(after)
					defer cancel()
					called := false
					out := begin(ctx, permits, func(context.Context) (int, error) {
						called = true
						return 1, nil
					})
					time.Sleep(after)
					end()
					synctest.Wait()
					r, ok := arrived(out)
					if !ok {
						problem = "the read still waits though its caller has gone"
						return
					}
					if !errors.Is(r.err, tc.want) || errors.Is(r.err, liveness.ErrReadTimeout) || r.took != after {
						problem = fmt.Sprintf("gave %v after %v; want %v after %v", r.err, r.took, tc.want, after)
						return
					}
					g.end()
					synctest.Wait()
					if called {
						problem = "the query was called"
						return
					}
					problem = canRunAtOnce(permits, n)
				})
				if problem != "" {
					rt.Fatal(problem)
				}
			})
		})
	}
}

// Criterion 4: the same holds for a context that had already ended, even with
// a permit free. Each is tried many times, since a choice between the free
// permit and the ended context could fall either way.
func TestACallerThatHadAlreadyLeftNeverReachesTheQuery(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name    string
		context func() (context.Context, context.CancelFunc)
		want    error
	}{
		{"cancelled", func() (context.Context, context.CancelFunc) { return cancelled, func() {} }, context.Canceled},
		{"past its deadline", func() (context.Context, context.CancelFunc) {
			return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		}, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := tc.context()
				defer cancel()
				const n = 2
				permits := liveness.NewPermits(n)
				for i := range 200 {
					called := false
					_, err := liveness.Read(ctx, permits, func(context.Context) (int, error) {
						called = true
						return 1, nil
					})
					if called {
						t.Fatalf("read %d called its query", i+1)
					}
					if !errors.Is(err, tc.want) || errors.Is(err, liveness.ErrReadTimeout) {
						t.Fatalf("read %d failed with %v, want %v", i+1, err, tc.want)
					}
				}
				if problem := canRunAtOnce(permits, n); problem != "" {
					t.Error(problem)
				}
			})
		})
	}
}

// Criterion 5: a read given no permits panics.
func TestAReadGivenNoPermitsPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("the read did not panic")
		}
	}()
	_, _ = liveness.Read(t.Context(), nil, func(context.Context) (int, error) { return 1, nil })
}
