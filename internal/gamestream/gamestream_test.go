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

// callLog records the order in which the notifier and the games were used.
type callLog struct {
	mu    sync.Mutex
	items []string
}

func (l *callLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = append(l.items, s)
}

func (l *callLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.items)
}

type fakeGames struct {
	mu      sync.Mutex
	log     *callLog
	version int64
	gone    bool
	aiDue   bool
	views   int
	reads   int
	gotID   storage.GameID
	gotWho  engine.PlayerID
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
	g.log.add("view")
	g.mu.Lock()
	g.views++
	n := g.views
	g.gotID, g.gotWho = id, player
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
	g.log.add("version")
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
	log     *callLog
	ch      chan struct{}
	started int
	stopped int
	gotID   storage.GameID
}

func (n *fakeNotifier) WatchGame(id storage.GameID) (<-chan struct{}, func()) {
	n.log.add("watch")
	n.mu.Lock()
	defer n.mu.Unlock()
	n.started++
	n.gotID = id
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
	log      *callLog
	games    *fakeGames
	notifier *fakeNotifier
	aiTurns  *fakeAITurns
	sink     *fakeSink
	stopping chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan error
	ended    bool
	err      error
	begin    time.Time
	endedAt  time.Time
}

// setup makes the fakes, with the game at version. Nothing runs yet.
func setup(t *testing.T, version int64) *harness {
	t.Helper()
	log := &callLog{}
	h := &harness{
		t:        t,
		log:      log,
		games:    &fakeGames{log: log, version: version},
		notifier: &fakeNotifier{log: log, ch: make(chan struct{}, 1)},
		aiTurns:  &fakeAITurns{},
		sink:     &fakeSink{},
		stopping: make(chan struct{}),
		done:     make(chan error, 1),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	return h
}

// start opens the stream, holding lastVersion, and lets it settle.
func (h *harness) start(lastVersion int64) {
	h.t.Helper()
	h.startWith(h.stopping, lastVersion)
}

func (h *harness) startWith(stopping <-chan struct{}, lastVersion int64) {
	h.t.Helper()
	streams := gamestream.New(h.games, h.notifier, h.aiTurns, liveness.NewPermits(1), stopping)
	h.begin = time.Now()
	go func() {
		err := streams.Run(h.ctx, gameID, playerID, lastVersion, h.sink)
		h.endedAt = time.Now()
		h.done <- err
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

// A last version of 0 holds nothing, so it is never answered with a heartbeat,
// whatever the version of the game.
func TestLastVersionZeroAlwaysGetsASnapshot(t *testing.T) {
	t.Parallel()
	for _, version := range []int64{0, 1, 2, 9} {
		t.Run(fmt.Sprint("game at ", version), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, version, 0)
				defer h.end()
				h.expect(snap(version))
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

func TestTheStreamReadsTheGameForItsCaller(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.bump(1)
		h.wake()
		h.games.mu.Lock()
		defer h.games.mu.Unlock()
		if h.games.gotID != gameID || h.games.gotWho != playerID {
			t.Errorf("the game read was %d for %d, want %d for %d", h.games.gotID, h.games.gotWho, gameID, playerID)
		}
		if h.notifier.gotID != gameID {
			t.Errorf("the game watched was %d, want %d", h.notifier.gotID, gameID)
		}
	})
}

// The stream begins to watch before it reads the game.
func TestTheStreamWatchesBeforeItReads(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		log := h.log.all()
		if len(log) < 2 || log[0] != "watch" || log[1] != "view" {
			t.Fatalf("the order of use was %v, want the watch first and then a read", log)
		}
	})
}

// A change that commits between the watch and the read, and is announced then,
// is not missed: the announcement is held for the stream.
func TestAChangeBetweenTheWatchAndTheReadIsNotMissed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		// The game is read at version 5; then a change commits and is
		// announced before the first message has been sent.
		var once sync.Once
		h.sink.before = func(message) error {
			once.Do(func() {
				h.games.bump(1)
				h.notifier.wake()
			})
			return nil
		}
		h.start(0)
		defer h.end()
		h.expect(snap(5), snap(6))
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

func TestAMissingGameAtOpeningIsAnErrorForACurrentCaller(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.remove()
		h.start(5)
		defer h.end()
		if err := h.result(); !errors.Is(err, storage.ErrNoGame) {
			t.Fatalf("the stream ended with %v, want ErrNoGame", err)
		}
		h.expect()
	})
}

// ---- while open ----

func TestAnAnnouncementWithoutAChangeSendsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		for range 3 {
			h.wake()
		}
		h.expect(snap(5))
		h.mustBeOpen()
	})
}

func TestAnAnnouncementAfterAChangeSendsASnapshot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.bump(1)
		h.wake()
		h.games.bump(2)
		h.wake()
		h.expect(snap(5), snap(6), snap(8))
	})
}

// Several changes before the stream reads give one snapshot, of the latest.
func TestChangesBeforeTheReadGiveOneSnapshot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		for range 4 {
			h.games.bump(1)
			h.notifier.wake()
		}
		synctest.Wait()
		got := h.sink.messages()
		last := got[len(got)-1]
		if last != snap(9) {
			t.Fatalf("sent %v, want the last to be the snapshot of version 9", got)
		}
		if n := len(got); n > 5 {
			t.Errorf("sent %d messages for four changes, want at most four snapshots after the first", n)
		}
	})
}

// A game found at an older version than the one sent is not sent again, and
// the versions never go down.
func TestAnOlderVersionIsNeverSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.set(4)
		h.wake()
		h.expect(snap(5))
		h.games.set(6)
		h.wake()
		h.expect(snap(5), snap(6))
	})
}

// ---- silence ----

func TestAHeartbeatAfterTenSecondsOfSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.pass(silence - justUnder)
		h.expect(snap(5))
		h.pass(justUnder)
		h.expect(snap(5), beat(5))
		// Every message starts the ten seconds again.
		h.pass(silence - justUnder)
		h.expect(snap(5), beat(5))
		h.pass(justUnder)
		h.expect(snap(5), beat(5), beat(5))
	})
}

func TestAHeartbeatNamesTheVersionHeld(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 5)
		defer h.end()
		h.games.bump(1)
		h.wake()
		h.pass(silence)
		h.expect(beat(5), snap(6), beat(6))
	})
}

// A snapshot starts the ten seconds again.
func TestASnapshotRestartsTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.pass(6 * time.Second)
		h.games.bump(1)
		h.wake()
		h.expect(snap(5), snap(6))
		h.pass(silence - justUnder)
		h.expect(snap(5), snap(6))
		h.pass(justUnder)
		h.expect(snap(5), snap(6), beat(6))
	})
}

// A wake-up that finds no change sends nothing, so it does not start the ten
// seconds again: the heartbeat comes ten seconds after the last message.
func TestAWakeUpWithoutAChangeDoesNotPostponeTheHeartbeat(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.pass(6 * time.Second)
		h.wake()
		h.expect(snap(5))
		h.pass(4 * time.Second)
		h.expect(snap(5), beat(5))
	})
}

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

func TestALostAnnouncementIsFoundForACurrentCaller(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 5)
		defer h.end()
		h.games.bump(1)
		h.pass(silence)
		h.expect(beat(5), snap(6))
	})
}

// A stream has no limit of its own: an hour of silence is heartbeats and no
// error.
func TestAStreamHasNoTimeLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 5)
		defer h.end()
		h.pass(time.Hour)
		h.mustBeOpen()
		got := h.sink.messages()
		if want := int(time.Hour / silence); len(got)-1 != want {
			t.Errorf("%d heartbeats in an hour, want %d", len(got)-1, want)
		}
		for _, m := range got {
			if m != beat(5) {
				t.Fatalf("sent %v in an hour of silence", m)
			}
		}
	})
}

// ---- a game that is gone ----

func TestADeletedGameFoundByAnAnnouncementIsSaidOnceAndEndsTheStream(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.games.remove()
		h.wake()
		if err := h.result(); err != nil {
			t.Fatalf("the stream ended with %v, want no error", err)
		}
		h.expect(snap(5), deleted)
		// Nothing follows.
		h.notifier.wake()
		h.pass(time.Minute)
		h.expect(snap(5), deleted)
		h.watchEnded()
	})
}

func TestADeletedGameFoundAfterTheSilenceIsSaid(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 5)
		defer h.end()
		h.games.remove()
		h.pass(silence)
		if err := h.result(); err != nil {
			t.Fatalf("the stream ended with %v, want no error", err)
		}
		h.expect(beat(5), deleted)
		h.pass(time.Minute)
		h.expect(beat(5), deleted)
		h.watchEnded()
	})
}

// ---- the reads of the database ----

// blockUntilDone is a read that never answers: it returns when its context
// ends, as a database call does.
func blockUntilDone(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamWhenOpening(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.onView = blockUntilDone
		h.start(0)
		defer h.end()
		h.mustBeOpen()
		h.pass(readLimit)
		err := h.result()
		if !errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
		}
		if took := h.endedAt.Sub(h.begin); took != readLimit {
			t.Errorf("the read was ended after %v, want %v", took, readLimit)
		}
		h.expect()
		h.watchEnded()
	})
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamAfterAnAnnouncement(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.onView = func(ctx context.Context, n int) error {
			if n == 1 {
				return nil
			}
			return blockUntilDone(ctx, n)
		}
		h.start(0)
		defer h.end()
		h.pass(2 * time.Second)
		woken := time.Now()
		h.notifier.wake()
		h.pass(readLimit - justUnder)
		h.mustBeOpen()
		h.pass(justUnder)
		err := h.result()
		if !errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
		}
		if took := h.endedAt.Sub(woken); took != readLimit {
			t.Errorf("the read was ended after %v, want %v", took, readLimit)
		}
		h.expect(snap(5))
		h.watchEnded()
	})
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.onVersion = blockUntilDone
		h.start(0)
		defer h.end()
		h.pass(silence)
		h.mustBeOpen()
		h.pass(readLimit)
		err := h.result()
		if !errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
		}
		if took := h.endedAt.Sub(h.begin); took != silence+readLimit {
			t.Errorf("the stream ended after %v, want %v", took, silence+readLimit)
		}
		h.expect(snap(5))
		h.watchEnded()
	})
}

// A read that fails for another reason ends the stream with that error, which
// is not a timeout.
func TestAReadThatFailsEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	boom := errors.New("the database refused")
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		run   func(h *harness)
	}{
		{
			"when opening",
			func(h *harness) {
				h.games.onView = func(context.Context, int) error { return boom }
			},
			func(*harness) {},
		},
		{
			"after an announcement",
			func(h *harness) {
				h.games.onView = func(_ context.Context, n int) error {
					if n > 1 {
						return boom
					}
					return nil
				}
			},
			func(h *harness) { h.wake() },
		},
		{
			"after the silence",
			func(h *harness) {
				h.games.onVersion = func(context.Context, int) error { return boom }
			},
			func(h *harness) { h.pass(silence) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, 5)
				tc.setup(h)
				h.start(0)
				defer h.end()
				tc.run(h)
				err := h.result()
				if !errors.Is(err, boom) {
					t.Fatalf("the stream ended with %v, want the read's error", err)
				}
				if errors.Is(err, liveness.ErrReadTimeout) {
					t.Errorf("the error %v is taken for a timeout", err)
				}
				h.watchEnded()
			})
		})
	}
}

// ---- ending ----

func TestClosingStoppingEndsAnOpenStreamWithNoError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.mustBeOpen()
		close(h.stopping)
		synctest.Wait()
		if err := h.result(); err != nil {
			t.Fatalf("the stream ended with %v, want no error", err)
		}
		h.expect(snap(5))
		h.watchEnded()
	})
}

func TestAStreamOpenedAfterStoppingIsRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		close(h.stopping)
		h.start(0)
		defer h.end()
		if err := h.result(); !errors.Is(err, liveness.ErrStopping) {
			t.Fatalf("the stream ended with %v, want ErrStopping", err)
		}
		h.expect()
		h.watchEnded()
	})
}

func TestAStreamOpenedAfterStoppingIsRefusedWhateverTheCallerHolds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		close(h.stopping)
		h.start(5)
		defer h.end()
		if err := h.result(); !errors.Is(err, liveness.ErrStopping) {
			t.Fatalf("the stream ended with %v, want ErrStopping", err)
		}
		h.expect()
	})
}

// A nil channel never closes: a server that is never stopped.
func TestANilStoppingChannelNeverEndsAStream(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.startWith(nil, 0)
		defer h.end()
		h.pass(time.Minute)
		h.mustBeOpen()
	})
}

func TestTheCallersContextEndingEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, 5, 0)
		defer h.end()
		h.cancel()
		synctest.Wait()
		if err := h.result(); !errors.Is(err, context.Canceled) {
			t.Fatalf("the stream ended with %v, want the context's error", err)
		}
		h.watchEnded()
	})
}

func TestTheCallersDeadlineEndingEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		h.ctx = ctx
		h.start(5)
		defer h.end()
		h.pass(25 * time.Second)
		if err := h.result(); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("the stream ended with %v, want the context's error", err)
		}
		h.watchEnded()
	})
}

// A caller that goes away during a read is not a timeout of the read.
func TestTheCallerGoingDuringAReadIsNotATimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.games.onView = func(ctx context.Context, n int) error {
			if n == 1 {
				return nil
			}
			return blockUntilDone(ctx, n)
		}
		h.start(0)
		defer h.end()
		h.wake()
		h.mustBeOpen()
		h.pass(time.Second)
		h.cancel()
		synctest.Wait()
		err := h.result()
		if !errors.Is(err, context.Canceled) || errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want the context's error and no timeout", err)
		}
		h.watchEnded()
	})
}

// ---- the sink ----

func TestAnErrorFromTheSinkEndsTheStreamWithThatError(t *testing.T) {
	t.Parallel()
	gone := errors.New("the transport has gone")
	for _, tc := range []struct {
		name    string
		version int64
		last    int64
		failOn  string // the kind of message that fails
		skip    int    // how many of that kind are sent first
		run     func(h *harness)
	}{
		{"the first snapshot", 5, 0, "snapshot", 0, func(*harness) {}},
		{"the first heartbeat", 5, 5, "heartbeat", 0, func(*harness) {}},
		{"a snapshot after a change", 5, 0, "snapshot", 1, func(h *harness) {
			h.games.bump(1)
			h.wake()
		}},
		{"a heartbeat after the silence", 5, 0, "heartbeat", 0, func(h *harness) { h.pass(silence) }},
		{"the notice of a deletion", 5, 0, "deleted", 0, func(h *harness) {
			h.games.remove()
			h.wake()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, tc.version)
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
				h.start(tc.last)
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

// A sink that blocks stalls the stream and nothing else: when it is let go the
// stream sends the game as it now is, once, and the versions only rise.
func TestAStalledSinkHoldsTheStreamAndThenCatchesUp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		release := make(chan struct{})
		h.sink.before = func(m message) error {
			if m != beat(5) {
				return nil
			}
			select {
			case <-release:
				return nil
			case <-h.ctx.Done():
				return h.ctx.Err()
			}
		}
		h.start(5)
		defer h.end()
		// The opening heartbeat is the one that blocks.
		h.mustBeOpen()
		h.games.bump(1)
		h.notifier.wake()
		h.pass(time.Minute)
		h.games.bump(1)
		h.notifier.wake()
		h.pass(time.Minute)
		if got := h.sink.messages(); len(got) != 0 {
			t.Fatalf("a stalled sink was sent %v", got)
		}
		close(release)
		synctest.Wait()
		h.expect(beat(5), snap(7))
		h.mustBeOpen()
	})
}

// A stalled sink is let go by the caller's context.
func TestACallerThatGoesFreesAStalledSink(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, 5)
		h.sink.before = func(m message) error {
			if m.kind != "heartbeat" {
				return nil
			}
			<-h.ctx.Done()
			return h.ctx.Err()
		}
		h.start(0)
		defer h.end()
		h.pass(silence)
		h.mustBeOpen()
		h.cancel()
		synctest.Wait()
		if err := h.result(); !errors.Is(err, context.Canceled) {
			t.Fatalf("the stream ended with %v, want the context's error", err)
		}
		h.watchEnded()
	})
}

// ---- the watch ----

// However the stream ends, its watch ends.
func TestTheWatchEndsWhateverEndsTheStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		do   func(h *harness)
	}{
		{"the caller goes", func(h *harness) { h.cancel() }},
		{"the server stops", func(h *harness) { close(h.stopping) }},
		{"the game is deleted", func(h *harness) { h.games.remove(); h.notifier.wake() }},
		{"a read fails", func(h *harness) {
			h.games.onView = func(context.Context, int) error { return errors.New("down") }
			h.notifier.wake()
		}},
		{"a read times out", func(h *harness) {
			h.games.onView = blockUntilDone
			h.notifier.wake()
			time.Sleep(readLimit)
		}},
		{"the sink fails", func(h *harness) {
			h.sink.mu.Lock()
			h.sink.before = func(message) error { return errors.New("gone") }
			h.sink.mu.Unlock()
			h.games.bump(1)
			h.notifier.wake()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, 5, 0)
				defer h.end()
				started, stopped := h.notifier.counts()
				if started != 1 || stopped != 0 {
					t.Fatalf("an open stream has begun %d watches and ended %d, want 1 and 0", started, stopped)
				}
				tc.do(h)
				synctest.Wait()
				_ = h.result()
				started, stopped = h.notifier.counts()
				if started != 1 || stopped < 1 {
					t.Errorf("the stream began %d watches and ended %d", started, stopped)
				}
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
