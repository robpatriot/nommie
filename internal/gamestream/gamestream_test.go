package gamestream_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/gameservice"
	"github.com/robpatriot/nommie/internal/gamestream"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// Every test runs inside a synctest bubble, so the ten seconds of silence and
// the three seconds of a read pass at once and nothing waits on real time.

const (
	gameID   = storage.GameID(42)
	playerID = engine.PlayerID(7)

	// The intervals of docs/live-updates.md, written out here and not taken
	// from the package.
	silence   = 10 * time.Second
	readLimit = 3 * time.Second
	justUnder = time.Millisecond
)

type message struct {
	kind    string // "snapshot", "heartbeat" or "deleted"
	version int64
}

func snap(v int64) message { return message{"snapshot", v} }
func beat(v int64) message { return message{"heartbeat", v} }

var deleted = message{kind: "deleted"}

// ---- fakes ----

type fakeGames struct {
	mu      sync.Mutex
	version int64
	gone    bool
	aiDue   bool
	views   int
	reads   int
	// onView and onVersion run before the read, with the number of the call
	// from 1. An error they return is the read's. They may block, and may
	// change the game.
	onView    func(ctx context.Context, n int) error
	onVersion func(ctx context.Context, n int) error
}

func (g *fakeGames) set(version int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.version = version
}

func (g *fakeGames) bump(n int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.version += n
}

func (g *fakeGames) setAIDue(due bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.aiDue = due
}

func (g *fakeGames) remove() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gone = true
}

func (g *fakeGames) current() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.version
}

func (g *fakeGames) View(ctx context.Context, id storage.GameID, player engine.PlayerID) (gameservice.Viewed, error) {
	g.mu.Lock()
	g.views++
	n := g.views
	hook := g.onView
	g.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n); err != nil {
			return gameservice.Viewed{}, err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gone {
		return gameservice.Viewed{}, fmt.Errorf("viewing game %d: %w", id, storage.ErrNoGame)
	}
	return gameservice.Viewed{Name: "table", Version: g.version, AIDue: g.aiDue}, nil
}

func (g *fakeGames) Version(ctx context.Context, id storage.GameID) (int64, error) {
	g.mu.Lock()
	g.reads++
	n := g.reads
	hook := g.onVersion
	g.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n); err != nil {
			return 0, err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gone {
		return 0, fmt.Errorf("reading the version of game %d: %w", id, storage.ErrNoGame)
	}
	return g.version, nil
}

type fakeNotifier struct {
	mu      sync.Mutex
	ch      chan struct{}
	started int
	stopped int
}

func (n *fakeNotifier) WatchGame(id storage.GameID) (<-chan struct{}, func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.started++
	return n.ch, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.stopped++
	}
}

// wake leaves a wake-up, as the real notifier does: one is held at most.
func (n *fakeNotifier) wake() {
	select {
	case n.ch <- struct{}{}:
	default:
	}
}

func (n *fakeNotifier) counts() (started, stopped int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.started, n.stopped
}

type fakeSink struct {
	mu   sync.Mutex
	sent []message
	// before runs before a message is sent, with the message. An error it
	// returns is the sink's: the message is then not sent. It may block.
	before func(m message) error
}

func (s *fakeSink) send(m message) error {
	s.mu.Lock()
	hook := s.before
	s.mu.Unlock()
	if hook != nil {
		if err := hook(m); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	return nil
}

func (s *fakeSink) Snapshot(v gameservice.Viewed) error { return s.send(snap(v.Version)) }
func (s *fakeSink) Heartbeat(version int64) error       { return s.send(beat(version)) }
func (s *fakeSink) Deleted() error                      { return s.send(deleted) }

func (s *fakeSink) messages() []message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

// fakeAITurns records the games whose AI moves were asked for.
type fakeAITurns struct {
	mu     sync.Mutex
	played []storage.GameID
}

func (a *fakeAITurns) Play(_ context.Context, id storage.GameID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.played = append(a.played, id)
}

func (a *fakeAITurns) games() []storage.GameID {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.played)
}

// harness runs one stream in a goroutine of the bubble.
type harness struct {
	t        *testing.T
	games    *fakeGames
	notifier *fakeNotifier
	aiTurns  *fakeAITurns
	sink     *fakeSink
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan error
	ended    bool
	err      error
}

// setup makes the fakes, with the game at version. Nothing runs yet.
func setup(t *testing.T, version int64) *harness {
	t.Helper()
	h := &harness{
		t:        t,
		games:    &fakeGames{version: version},
		notifier: &fakeNotifier{ch: make(chan struct{}, 1)},
		aiTurns:  &fakeAITurns{},
		sink:     &fakeSink{},
		done:     make(chan error, 1),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	return h
}

// start opens the stream, holding lastVersion, and lets it settle.
func (h *harness) start(lastVersion int64) {
	h.t.Helper()
	h.startWith(liveness.NewPermits(1), lastVersion)
}

func (h *harness) startWith(permits *liveness.Permits, lastVersion int64) {
	h.t.Helper()
	streams := gamestream.New(h.games, h.notifier, h.aiTurns, permits, nil)
	go func() {
		h.done <- streams.Run(h.ctx, gameID, playerID, lastVersion, h.sink)
	}()
	synctest.Wait()
}

// open is setup and start in one.
func open(t *testing.T, version, lastVersion int64) *harness {
	t.Helper()
	h := setup(t, version)
	h.start(lastVersion)
	return h
}

// finished reports whether Run has returned, and what it returned.
func (h *harness) finished() (bool, error) {
	if h.ended {
		return true, h.err
	}
	select {
	case h.err = <-h.done:
		h.ended = true
	default:
	}
	return h.ended, h.err
}

// mustBeOpen fails the test if Run has returned.
func (h *harness) mustBeOpen() {
	h.t.Helper()
	if ended, err := h.finished(); ended {
		h.t.Fatalf("the stream ended, with %v", err)
	}
}

// result requires Run to have returned and gives its error.
func (h *harness) result() error {
	h.t.Helper()
	ended, err := h.finished()
	if !ended {
		h.t.Fatal("the stream is still open")
	}
	return err
}

// end stops whatever still runs. Every test defers it.
func (h *harness) end() {
	h.cancel()
	if !h.ended {
		h.err = <-h.done
		h.ended = true
	}
}

func (h *harness) pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func (h *harness) wake() {
	h.notifier.wake()
	synctest.Wait()
}

func (h *harness) expect(want ...message) {
	h.t.Helper()
	if got := h.sink.messages(); !slices.Equal(got, want) {
		h.t.Fatalf("sent %v, want %v", got, want)
	}
}

// watchEnded requires the watch to have been ended as often as begun.
func (h *harness) watchEnded() {
	h.t.Helper()
	started, stopped := h.notifier.counts()
	if started != stopped {
		h.t.Errorf("%d watches begun, %d ended", started, stopped)
	}
}

// ---- opening ----

// The first message is a snapshot when the caller holds nothing, or something
// other than the current version.
func TestOpensWithASnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		version, had int64
	}{
		{"holding nothing", 5, 0},
		{"holding an older version", 5, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, tc.version, tc.had)
				defer h.end()
				h.mustBeOpen()
				h.expect(snap(tc.version))
			})
		})
	}
}

// When the caller holds the current version the stream opens with a heartbeat
// and no snapshot is sent until the game changes.
func TestOpensWithAHeartbeatWhenTheCallerIsCurrent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 5)
		defer h.end()
		h.expect(beat(5))
		h.wake()
		h.expect(beat(5))

		h.games.bump(1)
		h.wake()
		h.expect(beat(5), snap(6))
	})
}

// The game is missing at opening: the error is ErrNoGame and nothing is sent.
func TestAMissingGameAtOpeningIsAnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.remove()
		h.start(0)
		defer h.end()
		err := h.result()
		if !errors.Is(err, storage.ErrNoGame) {
			t.Fatalf("the stream ended with %v, want ErrNoGame", err)
		}
		h.expect()
		h.watchEnded()
	})
}

// ---- silence ----

// A change whose announcement was lost is found after the silence, and is sent
// as the snapshot, not as a heartbeat.
func TestALostAnnouncementIsFoundAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.bump(2)
		h.pass(silence - justUnder)
		h.expect(snap(5))
		h.pass(justUnder)
		h.expect(snap(5), snap(7))
		h.pass(silence)
		h.expect(snap(5), snap(7), beat(7))
	})
}

// ---- the reads of the database ----

// blockUntilDone is a read that never answers: it returns when its context
// ends, as a database call does.
func blockUntilDone(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

// ---- the sink ----

func TestAnErrorFromTheSinkEndsTheStreamWithThatError(t *testing.T) {
	t.Parallel()
	gone := errors.New("the transport has gone")
	for _, tc := range []struct {
		name   string
		failOn string // the kind of message that fails
		skip   int    // how many of that kind are sent first
		run    func(h *harness)
	}{
		{"a snapshot after a change", "snapshot", 1, func(h *harness) {
			h.games.bump(1)
			h.wake()
		}},
		{"a heartbeat after the silence", "heartbeat", 0, func(h *harness) { h.pass(silence) }},
		{"the notice of a deletion", "deleted", 0, func(h *harness) {
			h.games.remove()
			h.wake()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, 5)
				seen := 0
				h.sink.before = func(m message) error {
					if m.kind != tc.failOn {
						return nil
					}
					seen++
					if seen <= tc.skip {
						return nil
					}
					return gone
				}
				h.start(0)
				defer h.end()
				tc.run(h)
				if err := h.result(); !errors.Is(err, gone) {
					t.Fatalf("the stream ended with %v, want the sink's error", err)
				}
				before := len(h.sink.messages())
				h.notifier.wake()
				h.pass(time.Minute)
				if got := len(h.sink.messages()); got != before {
					t.Errorf("%d messages followed the error", got-before)
				}
				h.watchEnded()
			})
		})
	}
}

// ---- the properties ----

// Whatever the changes, the announcements that were lost and the silences,
// the snapshots sent rise in version without a repeat, a heartbeat names the
// version held, nothing newer than the game is sent, and once an
// announcement has come the stream holds the game's version.
func TestWhatTheStreamSendsOnlyMovesForward(t *testing.T) {
	t.Parallel()
	type step struct {
		kind int // 0 change and announce, 1 change unannounced, 2 announce, 3 wait
		by   int64
		wait time.Duration
	}
	rapid.Check(t, func(rt *rapid.T) {
		// Everything is drawn before the bubble, which cannot hold rapid.
		version := rapid.Int64Range(1, 5).Draw(rt, "version")
		last := rapid.Int64Range(0, version).Draw(rt, "last version")
		steps := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) step {
			return step{
				kind: rapid.IntRange(0, 3).Draw(rt, "kind"),
				by:   rapid.Int64Range(1, 3).Draw(rt, "by"),
				wait: time.Duration(rapid.IntRange(1, 25).Draw(rt, "seconds")) * time.Second,
			}
		}), 0, 25).Draw(rt, "steps")

		problem := ""
		synctest.Test(t, func(t *testing.T) {
			h := setup(t, version)
			h.start(last)
			defer h.end()

			// held is the version the caller holds, worked out from what the
			// stream has sent.
			held := int64(0)
			if last != 0 && last == version {
				held = last
			}
			checked := 0
			check := func() string {
				sent := h.sink.messages()
				for _, m := range sent[checked:] {
					switch m.kind {
					case "snapshot":
						if m.version <= held {
							return fmt.Sprintf("snapshot of version %d after holding %d", m.version, held)
						}
						if m.version > h.games.current() {
							return fmt.Sprintf("snapshot of version %d, newer than the game's %d", m.version, h.games.current())
						}
						held = m.version
					case "heartbeat":
						if m.version != held {
							return fmt.Sprintf("heartbeat of version %d while holding %d", m.version, held)
						}
					default:
						return fmt.Sprintf("sent %v", m)
					}
				}
				checked = len(sent)
				return ""
			}
			if problem = check(); problem != "" {
				return
			}
			want := snap(version)
			if last != 0 && last == version {
				want = beat(version)
			}
			if got := h.sink.messages(); !slices.Equal(got, []message{want}) {
				problem = fmt.Sprintf("opened with %v, want %v", got, want)
				return
			}

			for _, s := range steps {
				switch s.kind {
				case 0:
					h.games.bump(s.by)
					h.wake()
				case 1:
					// A change whose announcement is lost.
					h.games.bump(s.by)
				case 2:
					h.wake()
				default:
					h.pass(s.wait)
				}
				if ended, err := h.finished(); ended {
					problem = fmt.Sprintf("the stream ended with %v", err)
					return
				}
				if problem = check(); problem != "" {
					return
				}
			}
			h.wake()
			if problem = check(); problem != "" {
				return
			}
			if held != h.games.current() {
				problem = fmt.Sprintf("after an announcement the stream holds %d, the game is at %d", held, h.games.current())
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}
