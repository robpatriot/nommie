package userstream_test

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
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/userstream"
)

// Every test runs inside a synctest bubble, so the ten seconds of silence and
// the three seconds of a read pass at once and nothing waits on real time.

const (
	playerID = engine.PlayerID(7)

	// The intervals of docs/live-updates.md, written out here and not taken
	// from the package.
	silence   = 10 * time.Second
	readLimit = 3 * time.Second
	justUnder = time.Millisecond
)

type list = []storage.GameID

// message is what the sink was sent. games is the list formatted, so that a
// message can be compared.
type message struct {
	kind  string // "waiting", "heartbeat" or "account"
	games string
	token string
}

func waiting(games list, token string) message {
	return message{"waiting", fmt.Sprint(games), token}
}

func beat(token string) message { return message{"heartbeat", "", token} }

// accountMessage is an account sent, formatted into games so that it can be
// compared.
func accountMessage(account storage.Account) message {
	return message{"account", fmt.Sprint(account), ""}
}

// ---- fakes ----

type fakeGames struct {
	mu    sync.Mutex
	games list
	reads int
	// onRead runs before a read, with the number of the call from 1. An error
	// it returns is the read's. It may block, and may change the list.
	onRead func(ctx context.Context, n int) error
}

func (g *fakeGames) set(games list) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.games = slices.Clone(games)
}

func (g *fakeGames) current() list {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.games)
}

func (g *fakeGames) WaitingGames(ctx context.Context, player engine.PlayerID) ([]storage.GameID, error) {
	g.mu.Lock()
	g.reads++
	n := g.reads
	hook := g.onRead
	g.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n); err != nil {
			return nil, err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.games), nil
}

// fakeAccounts holds one account and counts its reads.
type fakeAccounts struct {
	mu      sync.Mutex
	account storage.Account
	reads   int
	// onRead runs before a read, with the number of the call from 1. An error
	// it returns is the read's. It may block, and may change the account.
	onRead func(ctx context.Context, n int) error
}

func (a *fakeAccounts) set(account storage.Account) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.account = account
}

func (a *fakeAccounts) Get(ctx context.Context, player engine.PlayerID) (storage.Account, error) {
	a.mu.Lock()
	a.reads++
	n := a.reads
	hook := a.onRead
	a.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n); err != nil {
			return storage.Account{}, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.account, nil
}

type fakeNotifier struct {
	mu      sync.Mutex
	ch      chan struct{}
	started int
	stopped int
}

func (n *fakeNotifier) WatchUser(id engine.PlayerID) (<-chan struct{}, func()) {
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
	// before runs before a message is sent. An error it returns is the sink's:
	// the message is then not sent. It may block.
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

func (s *fakeSink) Waiting(games []storage.GameID, token string) error {
	return s.send(waiting(games, token))
}

func (s *fakeSink) Heartbeat(token string) error { return s.send(beat(token)) }

func (s *fakeSink) Account(account storage.Account) error {
	return s.send(accountMessage(account))
}

func (s *fakeSink) messages() []message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

// harness runs one stream in a goroutine of the bubble.
type harness struct {
	t        *testing.T
	games    *fakeGames
	accounts *fakeAccounts
	notifier *fakeNotifier
	sink     *fakeSink
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan error
	ended    bool
	err      error
}

// setup makes the fakes, with the waiting games as given. Nothing runs yet.
func setup(t *testing.T, games list) *harness {
	t.Helper()
	h := &harness{
		t:        t,
		games:    &fakeGames{games: slices.Clone(games)},
		accounts: &fakeAccounts{account: storage.Account{ID: playerID, DisplayName: "Sam"}},
		notifier: &fakeNotifier{ch: make(chan struct{}, 1)},
		sink:     &fakeSink{},
		done:     make(chan error, 1),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	return h
}

func (h *harness) start(lastToken string) {
	h.t.Helper()
	h.startWith(liveness.NewPermits(1), lastToken)
}

func (h *harness) startWith(permits *liveness.Permits, lastToken string) {
	h.t.Helper()
	streams := userstream.New(h.games, h.accounts, h.notifier, permits, nil)
	go func() {
		h.done <- streams.Run(h.ctx, playerID, lastToken, h.sink)
	}()
	synctest.Wait()
}

func open(t *testing.T, games list, lastToken string) *harness {
	t.Helper()
	h := setup(t, games)
	h.start(lastToken)
	return h
}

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

func (h *harness) mustBeOpen() {
	h.t.Helper()
	if ended, err := h.finished(); ended {
		h.t.Fatalf("the stream ended, with %v", err)
	}
}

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

// sent returns what the sink was sent after the account that opens every
// stream, and fails the test if the first message is anything else.
func (h *harness) sent() []message {
	h.t.Helper()
	all := h.sink.messages()
	if len(all) == 0 {
		return nil
	}
	if all[0].kind != "account" {
		h.t.Fatalf("the first message was %v, want an account", all[0])
	}
	return all[1:]
}

// expect checks what was sent after the opening account.
func (h *harness) expect(want ...message) {
	h.t.Helper()
	if got := h.sent(); !slices.Equal(got, want) {
		h.t.Fatalf("sent %v, want %v", got, want)
	}
}

func (h *harness) watchEnded() {
	h.t.Helper()
	started, stopped := h.notifier.counts()
	if started != stopped {
		h.t.Errorf("%d watches begun, %d ended", started, stopped)
	}
}

// tokenFor learns the token of a list from the stream, as a caller does: by
// opening one that holds nothing and reading what it is sent. It must run in
// a bubble.
func tokenFor(t *testing.T, games list) string {
	t.Helper()
	h := open(t, games, "")
	defer h.end()
	got := h.sent()
	if len(got) != 1 || got[0].kind != "waiting" {
		t.Fatalf("a stream that holds nothing was sent %v, want the list", got)
	}
	return got[0].token
}

// ---- tokens ----

func TestTheTokenIsNeverEmptyAndFollowsTheListAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lists := []list{nil, {1}, {2}, {1, 2}, {2, 1}, {1, 2, 3}, {3, 2, 1}, {1, 3, 2}}
		seen := map[string]int{}
		for i, l := range lists {
			token := tokenFor(t, l)
			if token == "" {
				t.Fatalf("the token of %v is empty", l)
			}
			if j, ok := seen[token]; ok {
				t.Fatalf("the lists %v and %v have one token", lists[j], l)
			}
			seen[token] = i
			// A second stream, and a second read, give the same token.
			if again := tokenFor(t, l); again != token {
				t.Errorf("the token of %v was %q and then %q", l, token, again)
			}
		}
	})
}

// ---- the reads of the database ----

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
		failOn string
		skip   int // how many of that kind are sent first
		run    func(h *harness)
	}{
		{"the opening account", "account", 0, func(*harness) {}},
		{"a list after a change", "waiting", 1, func(h *harness) {
			h.games.set(list{1, 2})
			h.wake()
		}},
		{"a heartbeat after the silence", "heartbeat", 0, func(h *harness) { h.pass(silence) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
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
				h.start("")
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

// ---- the property ----

// Whatever the changes, the announcements that were lost and the silences,
// every list sent is the whole list as it then stood, a list is never sent
// twice running, a heartbeat names the list held, and once an announcement
// has come the stream holds the current list.
func TestWhatTheStreamSendsFollowsTheList(t *testing.T) {
	t.Parallel()
	type step struct {
		kind  int // 0 change and announce, 1 change unannounced, 2 announce, 3 wait
		games list
		wait  time.Duration
	}
	rapid.Check(t, func(rt *rapid.T) {
		id := rapid.Custom(func(rt *rapid.T) storage.GameID {
			return storage.GameID(rapid.IntRange(1, 4).Draw(rt, "id"))
		})
		games := rapid.SliceOfNDistinct(id, 0, 4, func(g storage.GameID) storage.GameID { return g })
		initial := games.Draw(rt, "initial")
		steps := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) step {
			return step{
				kind:  rapid.IntRange(0, 3).Draw(rt, "kind"),
				games: games.Draw(rt, "games"),
				wait:  time.Duration(rapid.IntRange(1, 25).Draw(rt, "seconds")) * time.Second,
			}
		}), 0, 20).Draw(rt, "steps")

		problem := ""
		synctest.Test(t, func(t *testing.T) {
			h := open(t, initial, "")
			defer h.end()

			heldToken := ""
			checked := 0
			check := func() string {
				sent := h.sent()
				for _, m := range sent[checked:] {
					switch m.kind {
					case "waiting":
						if m.token == heldToken {
							return fmt.Sprintf("the list %s was sent again", m.games)
						}
						heldToken = m.token
					case "heartbeat":
						if m.token != heldToken {
							return fmt.Sprintf("heartbeat of %q while holding %q", m.token, heldToken)
						}
					}
				}
				checked = len(sent)
				return ""
			}
			if problem = check(); problem != "" {
				return
			}
			if got := h.sent(); len(got) != 1 || got[0].kind != "waiting" || got[0].games != fmt.Sprint(initial) {
				problem = fmt.Sprintf("opened with %v, want the list %v", got, initial)
				return
			}

			for _, s := range steps {
				switch s.kind {
				case 0:
					h.games.set(s.games)
					h.wake()
				case 1:
					h.games.set(s.games)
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
			// What the stream holds is the current list: a heartbeat now would
			// carry the token of the list as it stands.
			if want := tokenFor(t, h.games.current()); heldToken != want {
				problem = fmt.Sprintf("after an announcement the stream holds %q, the list's token is %q", heldToken, want)
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}
