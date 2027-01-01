package liveness_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/liveness"
)

// The ten seconds of silence, written out here and not taken from the package.
const silenceLimit = 10 * time.Second

// answer is what one method of the follower gives.
type answer struct {
	outcome liveness.Outcome
	err     error
}

var sent = answer{outcome: liveness.Sent}

// follower is a stream made for these tests. A nil open, changed or silent
// answers Sent.
type follower struct {
	watchErr error
	open     func() answer
	changed  func() answer
	silent   func() answer

	mu    sync.Mutex
	watch chan struct{}
	start time.Time
	// log names every call in turn, the end of the watch included.
	log []string
	// at holds how long after the opening each method was called.
	at map[string][]time.Duration
}

func (f *follower) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.at == nil {
		f.at = map[string][]time.Duration{}
		f.start = time.Now()
	}
	f.log = append(f.log, call)
	f.at[call] = append(f.at[call], time.Since(f.start))
}

// announce leaves a wake-up on the watch, which holds one. Before Watch has
// been called it is lost.
func (f *follower) announce() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watch == nil {
		return
	}
	select {
	case f.watch <- struct{}{}:
	default:
	}
}

func (f *follower) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.log)
}

func (f *follower) times(call string) []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.at[call])
}

func (f *follower) Watch() (<-chan struct{}, func(), error) {
	f.record("Watch")
	if f.watchErr != nil {
		return nil, nil, f.watchErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watch = make(chan struct{}, 1)
	return f.watch, func() { f.record("stop") }, nil
}

func (f *follower) step(call string, what func() answer) (liveness.Outcome, error) {
	f.record(call)
	a := sent
	if what != nil {
		a = what()
	}
	return a.outcome, a.err
}

func (f *follower) Open(context.Context) (liveness.Outcome, error) {
	return f.step("Open", f.open)
}

func (f *follower) Changed(context.Context) (liveness.Outcome, error) {
	return f.step("Changed", f.changed)
}

func (f *follower) Silent(context.Context) (liveness.Outcome, error) {
	return f.step("Silent", f.silent)
}

// follow runs the stream and returns where its error arrives, once it is as far
// as it can go.
func follow(ctx context.Context, stopping <-chan struct{}, f liveness.Follower) <-chan error {
	out := make(chan error, 1)
	go func() { out <- liveness.Follow(ctx, stopping, f) }()
	synctest.Wait()
	return out
}

// F1.
func TestAChangeAnnouncedWhileOpeningIsLookedFor(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f := &follower{}
		f.open = func() answer {
			f.announce()
			return sent
		}
		follow(ctx, nil, f)

		if got, want := f.calls(), []string{"Watch", "Open", "Changed"}; !slices.Equal(got, want) {
			t.Fatalf("calls were %v, want %v", got, want)
		}
	})
}

// F2.
func TestChangesAnnouncedDuringASlowLookBringOneMore(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const slow = time.Minute
		looks := 0
		f := &follower{}
		f.changed = func() answer {
			looks++
			if looks == 1 {
				time.Sleep(slow)
			}
			return sent
		}
		follow(ctx, nil, f)
		f.announce()
		synctest.Wait()
		for range 3 {
			f.announce()
		}
		pass(slow)
		pass(slow)

		if got := f.times("Changed"); !slices.Equal(got, []time.Duration{0, slow}) {
			t.Fatalf("Changed was called at %v, want at the announcement and once more when that call returned", got)
		}
	})
}

// F3.
func TestSilentIsCalledAfterEveryTenSecondsOfSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		outcomes := []liveness.Outcome{liveness.Quiet, liveness.Sent, liveness.Quiet, liveness.Quiet}
		f := &follower{}
		f.silent = func() answer {
			a := sent
			if len(outcomes) > 0 {
				a.outcome, outcomes = outcomes[0], outcomes[1:]
			}
			return a
		}
		follow(ctx, nil, f)

		pass(silenceLimit - time.Millisecond)
		if got := f.times("Silent"); len(got) != 0 {
			t.Fatalf("Silent was called at %v, before ten seconds were up", got)
		}
		pass(3*silenceLimit + silenceLimit/2)
		want := []time.Duration{silenceLimit, 2 * silenceLimit, 3 * silenceLimit, 4 * silenceLimit}
		if got := f.times("Silent"); !slices.Equal(got, want) {
			t.Fatalf("Silent was called at %v, want %v", got, want)
		}
	})
}

// F4.
func TestOnlyAChangeThatSentStartsTheTenSecondsAgain(t *testing.T) {
	t.Parallel()
	const woken = 4 * time.Second
	for _, tc := range []struct {
		name    string
		outcome liveness.Outcome
		due     time.Duration
	}{
		{"sent", liveness.Sent, woken + silenceLimit},
		{"quiet", liveness.Quiet, silenceLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				f := &follower{changed: func() answer { return answer{outcome: tc.outcome} }}
				follow(ctx, nil, f)
				pass(woken)
				f.announce()
				synctest.Wait()
				pass(tc.due - woken + time.Second)

				if got := f.times("Silent"); !slices.Equal(got, []time.Duration{tc.due}) {
					t.Fatalf("Silent was called at %v, want at %v alone", got, tc.due)
				}
			})
		})
	}
}

// F5, F6, F7, F9 and F10.
func TestHowAStreamEnds(t *testing.T) {
	t.Parallel()
	failed := errors.New("the stream failed")
	fails := func() answer { return answer{err: failed} }
	ends := func() answer { return answer{outcome: liveness.Ended} }

	// running is what a case may do to an open stream to bring about its end.
	type running struct {
		f        *follower
		cancel   context.CancelFunc
		stopping chan struct{}
	}
	announced := func(r running) { r.f.announce() }
	silent := func(running) { pass(silenceLimit) }

	for _, tc := range []struct {
		name     string
		follower *follower
		// deadline, when set, is how long the caller's context lasts.
		deadline time.Duration
		bring    func(running)
		want     error
		calls    []string
	}{
		{name: "Watch fails", follower: &follower{watchErr: failed},
			want: failed, calls: []string{"Watch"}},
		{name: "Open fails", follower: &follower{open: fails},
			want: failed, calls: []string{"Watch", "Open", "stop"}},
		{name: "Changed fails", follower: &follower{changed: fails}, bring: announced,
			want: failed, calls: []string{"Watch", "Open", "Changed", "stop"}},
		{name: "Silent fails", follower: &follower{silent: fails}, bring: silent,
			want: failed, calls: []string{"Watch", "Open", "Silent", "stop"}},
		{name: "Open ends it", follower: &follower{open: ends},
			calls: []string{"Watch", "Open", "stop"}},
		{name: "Changed ends it", follower: &follower{changed: ends}, bring: announced,
			calls: []string{"Watch", "Open", "Changed", "stop"}},
		{name: "Silent ends it", follower: &follower{silent: ends}, bring: silent,
			calls: []string{"Watch", "Open", "Silent", "stop"}},
		{name: "the server stops", bring: func(r running) { close(r.stopping) },
			calls: []string{"Watch", "Open", "stop"}},
		{name: "the caller cancels", bring: func(r running) { r.cancel() },
			want: context.Canceled, calls: []string{"Watch", "Open", "stop"}},
		{name: "the caller's deadline passes", deadline: time.Second, bring: func(running) { pass(time.Second) },
			want: context.DeadlineExceeded, calls: []string{"Watch", "Open", "stop"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				if tc.deadline > 0 {
					ctx, cancel = context.WithTimeout(t.Context(), tc.deadline)
				}
				defer cancel()
				stopping := make(chan struct{})
				f := tc.follower
				if f == nil {
					f = &follower{}
				}
				out := follow(ctx, stopping, f)
				if tc.bring != nil {
					tc.bring(running{f, cancel, stopping})
					synctest.Wait()
				}

				select {
				case err := <-out:
					if !errors.Is(err, tc.want) {
						t.Errorf("the stream ended with %v, want %v", err, tc.want)
					}
				default:
					t.Fatalf("the stream goes on after %v", f.calls())
				}
				f.announce()
				pass(2 * silenceLimit)
				if got := f.calls(); !slices.Equal(got, tc.calls) {
					t.Errorf("calls were %v, want %v", got, tc.calls)
				}
			})
		})
	}
}

// F8.
func TestAStreamBegunAsTheServerStopsIsRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		stopping := make(chan struct{})
		close(stopping)
		f := &follower{}
		out := follow(ctx, stopping, f)

		select {
		case err := <-out:
			if !errors.Is(err, liveness.ErrStopping) {
				t.Errorf("the stream ended with %v, want ErrStopping", err)
			}
		default:
			t.Error("the stream was not refused")
		}
		if got := f.calls(); len(got) != 0 {
			t.Errorf("calls were %v, want none", got)
		}
	})
}
