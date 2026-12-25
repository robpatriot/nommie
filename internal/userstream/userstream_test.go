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
	mu     sync.Mutex
	log    *callLog
	games  list
	reads  int
	gotWho engine.PlayerID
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
	g.log.add("read")
	g.mu.Lock()
	g.reads++
	n := g.reads
	g.gotWho = player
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
	log     *callLog
	account storage.Account
	reads   int
	gotWho  engine.PlayerID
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
	a.log.add("account")
	a.mu.Lock()
	a.reads++
	n := a.reads
	a.gotWho = player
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
	log     *callLog
	ch      chan struct{}
	started int
	stopped int
	gotID   engine.PlayerID
}

func (n *fakeNotifier) WatchUser(id engine.PlayerID) (<-chan struct{}, func()) {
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
	log      *callLog
	games    *fakeGames
	accounts *fakeAccounts
	notifier *fakeNotifier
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

// setup makes the fakes, with the waiting games as given. Nothing runs yet.
func setup(t *testing.T, games list) *harness {
	t.Helper()
	log := &callLog{}
	h := &harness{
		t:        t,
		log:      log,
		games:    &fakeGames{log: log, games: slices.Clone(games)},
		accounts: &fakeAccounts{log: log, account: storage.Account{ID: playerID, DisplayName: "Sam"}},
		notifier: &fakeNotifier{log: log, ch: make(chan struct{}, 1)},
		sink:     &fakeSink{},
		stopping: make(chan struct{}),
		done:     make(chan error, 1),
	}
	h.ctx, h.cancel = context.WithCancel(context.Background())
	return h
}

func (h *harness) start(lastToken string) {
	h.t.Helper()
	h.startWith(h.stopping, lastToken)
}

func (h *harness) startWith(stopping <-chan struct{}, lastToken string) {
	h.t.Helper()
	streams := userstream.New(h.games, h.accounts, h.notifier, liveness.NewPermits(1), stopping)
	h.begin = time.Now()
	go func() {
		err := streams.Run(h.ctx, playerID, lastToken, h.sink)
		h.endedAt = time.Now()
		h.done <- err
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

// ---- opening ----

// A caller that holds nothing is sent the list, even an empty one.
func TestAnEmptyLastTokenGetsTheList(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		games list
	}{
		{"a list", list{3, 1, 2}},
		{"one game", list{9}},
		{"an empty list", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, tc.games, "")
				defer h.end()
				h.mustBeOpen()
				got := h.sent()
				if len(got) != 1 || got[0].kind != "waiting" || got[0].games != fmt.Sprint(tc.games) {
					t.Fatalf("sent %v, want the list %v alone", got, tc.games)
				}
				if got[0].token == "" {
					t.Error("the token is empty")
				}
			})
		})
	}
}

// A token that names the list as it stands is answered with a heartbeat of
// that token, and no list.
func TestACurrentLastTokenGetsAHeartbeat(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		games list
	}{
		{"a list", list{4, 2}},
		{"an empty list", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				token := tokenFor(t, tc.games)
				h := open(t, tc.games, token)
				defer h.end()
				h.mustBeOpen()
				h.expect(beat(token))
				// Nothing is sent until the list changes.
				h.wake()
				h.expect(beat(token))
			})
		})
	}
}

// Any other token gets the list.
func TestAnotherLastTokenGetsTheList(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		held list
		now  list
		junk string
	}{
		{"the token of another list", list{1, 2}, list{1, 3}, ""},
		{"the token of the list in another order", list{1, 2}, list{2, 1}, ""},
		{"the token of the empty list", nil, list{5}, ""},
		{"a token that names nothing", nil, list{5}, "not a token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				token := tc.junk
				if token == "" {
					token = tokenFor(t, tc.held)
				}
				h := open(t, tc.now, token)
				defer h.end()
				got := h.sent()
				if len(got) != 1 || got[0].kind != "waiting" || got[0].games != fmt.Sprint(tc.now) {
					t.Fatalf("sent %v, want the list %v alone", got, tc.now)
				}
			})
		})
	}
}

func TestTheStreamWatchesAndReadsForItsPlayer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.games.mu.Lock()
		defer h.games.mu.Unlock()
		if h.games.gotWho != playerID {
			t.Errorf("the list read was for %d, want %d", h.games.gotWho, playerID)
		}
		if h.notifier.gotID != playerID {
			t.Errorf("the user watched was %d, want %d", h.notifier.gotID, playerID)
		}
	})
}

func TestTheStreamWatchesBeforeItReads(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"", "something"} {
		t.Run(fmt.Sprintf("last token %q", last), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, list{1}, last)
				defer h.end()
				log := h.log.all()
				if len(log) < 2 || log[0] != "watch" || !slices.Contains(log, "read") || !slices.Contains(log, "account") {
					t.Fatalf("the order of use was %v, want the watch first and then the reads", log)
				}
			})
		})
	}
}

// A change that commits after the first read and is announced then, before the
// first message has been sent, still reaches the caller: the announcement is
// held for the stream.
func TestAChangeBetweenTheWatchAndTheFirstMessageIsNotMissed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		var once sync.Once
		h.sink.before = func(m message) error {
			if m.kind == "account" {
				return nil
			}
			once.Do(func() {
				h.games.set(list{1, 2})
				h.notifier.wake()
			})
			return nil
		}
		h.start("")
		defer h.end()
		got := h.sent()
		if len(got) != 2 || got[0].games != "[1]" || got[1].games != "[1 2]" {
			t.Fatalf("sent %v, want [1] and then [1 2]", got)
		}
	})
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

// The same list has the same token across messages of one stream, and across
// streams.
func TestTheTokenIsTheSameAcrossMessagesAndStreams(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		first := h.sent()[0].token
		h.games.set(list{2, 1})
		h.wake()
		h.games.set(list{1, 2})
		h.wake()
		got := h.sent()
		if len(got) != 3 {
			t.Fatalf("sent %v, want three lists", got)
		}
		if got[2].token != first {
			t.Errorf("the same list had tokens %q and %q", first, got[2].token)
		}
		if got[1].token == first {
			t.Error("the list in another order has the same token")
		}
		h.pass(silence)
		got = h.sent()
		if last := got[len(got)-1]; last != beat(first) {
			t.Errorf("the heartbeat was %v, want one of %q", last, first)
		}
		if other := tokenFor(t, list{1, 2}); other != first {
			t.Errorf("another stream gave %q, want %q", other, first)
		}
	})
}

func TestTheTokenOfTwoListsIsTheSameOnlyIfTheListsAre(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		id := rapid.Custom(func(rt *rapid.T) storage.GameID {
			return storage.GameID(rapid.IntRange(1, 6).Draw(rt, "id"))
		})
		a := rapid.SliceOfNDistinct(id, 0, 5, func(g storage.GameID) storage.GameID { return g }).Draw(rt, "a")
		b := rapid.SliceOfNDistinct(id, 0, 5, func(g storage.GameID) storage.GameID { return g }).Draw(rt, "b")
		problem := ""
		synctest.Test(t, func(t *testing.T) {
			ta, tb := tokenFor(t, a), tokenFor(t, b)
			switch {
			case ta == "" || tb == "":
				problem = fmt.Sprintf("an empty token for %v or %v", a, b)
			case slices.Equal(a, b) != (ta == tb):
				problem = fmt.Sprintf("lists %v and %v have tokens %q and %q", a, b, ta, tb)
			}
		})
		if problem != "" {
			rt.Fatal(problem)
		}
	})
}

// ---- while open ----

func TestAnAnnouncementWithoutAChangeSendsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		first := h.sent()
		for range 3 {
			h.wake()
		}
		h.expect(first...)
		h.mustBeOpen()
	})
}

func TestAnAnnouncementAfterAChangeSendsTheList(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		h.games.set(list{1, 2, 3})
		h.wake()
		h.games.set(nil)
		h.wake()
		got := h.sent()
		if len(got) != 3 || got[1].games != "[1 2 3]" || got[2].games != "[]" || got[2].kind != "waiting" {
			t.Fatalf("sent %v, want [1 2], [1 2 3] and []", got)
		}
	})
}

// A changed order alone counts as a change.
func TestAChangedOrderIsSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2, 3}, "")
		defer h.end()
		h.games.set(list{3, 1, 2})
		h.wake()
		got := h.sent()
		if len(got) != 2 || got[1].kind != "waiting" || got[1].games != "[3 1 2]" {
			t.Fatalf("sent %v, want the list in its new order", got)
		}
		if got[0].token == got[1].token {
			t.Error("the two orders have one token")
		}
	})
}

// A caller that was current and then sees a change is sent the list.
func TestAChangeAfterACurrentOpeningIsSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		token := tokenFor(t, list{1})
		h := open(t, list{1}, token)
		defer h.end()
		h.games.set(list{1, 2})
		h.wake()
		got := h.sent()
		if len(got) != 2 || got[0] != beat(token) || got[1].kind != "waiting" || got[1].games != "[1 2]" {
			t.Fatalf("sent %v, want a heartbeat and then [1 2]", got)
		}
	})
}

// A list that changed and changed back before anything was read sends nothing
// new.
func TestAListThatChangedAndChangedBackSendsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		first := h.sent()
		h.games.set(list{2, 1})
		h.games.set(list{1, 2})
		h.wake()
		h.expect(first...)
	})
}

func TestAListThatChangedAndChangedBackIsAHeartbeatAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		token := h.sent()[0].token
		h.games.set(list{2, 1})
		h.games.set(list{1, 2})
		h.pass(silence)
		got := h.sent()
		if len(got) != 2 || got[1] != beat(token) {
			t.Fatalf("sent %v, want the list and a heartbeat of its token", got)
		}
	})
}

// ---- silence ----

func TestAHeartbeatAfterTenSecondsOfSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()[0]
		h.pass(silence - justUnder)
		h.expect(first)
		h.pass(justUnder)
		h.expect(first, beat(first.token))
		// Every message starts the ten seconds again.
		h.pass(silence - justUnder)
		h.expect(first, beat(first.token))
		h.pass(justUnder)
		h.expect(first, beat(first.token), beat(first.token))
	})
}

// The opening heartbeat starts the ten seconds too.
func TestTheOpeningHeartbeatStartsTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		token := tokenFor(t, list{1})
		h := open(t, list{1}, token)
		defer h.end()
		h.pass(silence - justUnder)
		h.expect(beat(token))
		h.pass(justUnder)
		h.expect(beat(token), beat(token))
	})
}

func TestAHeartbeatNamesTheListHeld(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.games.set(list{1, 2})
		h.wake()
		second := h.sent()[1]
		h.pass(silence)
		got := h.sent()
		if len(got) != 3 || got[2] != beat(second.token) {
			t.Fatalf("sent %v, want a heartbeat of the second list's token", got)
		}
	})
}

// A list restarts the ten seconds.
func TestAListRestartsTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.pass(6 * time.Second)
		h.games.set(list{1, 2})
		h.wake()
		second := h.sent()[1]
		h.pass(silence - justUnder)
		if n := len(h.sent()); n != 2 {
			t.Fatalf("%d messages sent, want 2", n)
		}
		h.pass(justUnder)
		got := h.sent()
		if len(got) != 3 || got[2] != beat(second.token) {
			t.Fatalf("sent %v, want a heartbeat at ten seconds after the list", got)
		}
	})
}

// A wake-up that finds no change sends nothing, so the heartbeat comes ten
// seconds after the last message.
func TestAWakeUpWithoutAChangeDoesNotPostponeTheHeartbeat(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()[0]
		h.pass(6 * time.Second)
		h.wake()
		h.expect(first)
		h.pass(4*time.Second - justUnder)
		h.expect(first)
		h.pass(justUnder)
		h.expect(first, beat(first.token))
	})
}

// A change whose announcement was lost is sent as the list, not as a
// heartbeat.
func TestALostAnnouncementIsFoundAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.games.set(list{1, 2})
		h.pass(silence - justUnder)
		if n := len(h.sent()); n != 1 {
			t.Fatalf("%d messages sent, want 1", n)
		}
		h.pass(justUnder)
		got := h.sent()
		if len(got) != 2 || got[1].kind != "waiting" || got[1].games != "[1 2]" {
			t.Fatalf("sent %v, want the new list", got)
		}
		h.pass(silence)
		got = h.sent()
		if len(got) != 3 || got[2] != beat(got[1].token) {
			t.Fatalf("sent %v, want a heartbeat of the new list", got)
		}
	})
}

func TestALostAnnouncementIsFoundForACurrentCaller(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		token := tokenFor(t, list{1})
		h := open(t, list{1}, token)
		defer h.end()
		h.games.set(nil)
		h.pass(silence)
		got := h.sent()
		if len(got) != 2 || got[0] != beat(token) || got[1].kind != "waiting" || got[1].games != "[]" {
			t.Fatalf("sent %v, want a heartbeat and then the empty list", got)
		}
	})
}

func TestAStreamHasNoTimeLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		token := tokenFor(t, list{1})
		h := open(t, list{1}, token)
		defer h.end()
		h.pass(time.Hour)
		h.mustBeOpen()
		got := h.sent()
		if want := int(time.Hour/silence) + 1; len(got) != want {
			t.Errorf("%d messages in an hour, want %d", len(got), want)
		}
		for _, m := range got {
			if m != beat(token) {
				t.Fatalf("sent %v in an hour of silence", m)
			}
		}
	})
}

// ---- the reads of the database ----

func blockUntilDone(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamWhenOpening(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"", "a token"} {
		t.Run(fmt.Sprintf("last token %q", last), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				h.games.onRead = blockUntilDone
				h.start(last)
				defer h.end()
				h.mustBeOpen()
				h.pass(readLimit - justUnder)
				h.mustBeOpen()
				h.pass(justUnder)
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
		})
	}
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamAfterAnAnnouncement(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.games.onRead = func(ctx context.Context, n int) error {
			if n == 1 {
				return nil
			}
			return blockUntilDone(ctx, n)
		}
		h.start("")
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
		if n := len(h.sent()); n != 1 {
			t.Errorf("%d messages sent, want 1", n)
		}
		h.watchEnded()
	})
}

func TestAReadThatOutlastsThreeSecondsEndsTheStreamAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.games.onRead = func(ctx context.Context, n int) error {
			if n == 1 {
				return nil
			}
			return blockUntilDone(ctx, n)
		}
		h.start("")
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
		if n := len(h.sent()); n != 1 {
			t.Errorf("%d messages sent, want 1", n)
		}
		h.watchEnded()
	})
}

// A read that answers within its three seconds is not cut short, however long
// the stream has been open.
func TestASlowReadThatAnswersInTimeIsNotAnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.games.onRead = func(ctx context.Context, _ int) error {
			select {
			case <-time.After(readLimit - justUnder):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		h.start("")
		defer h.end()
		h.pass(readLimit)
		h.mustBeOpen()
		if n := len(h.sent()); n != 1 {
			t.Errorf("%d messages sent, want 1", n)
		}
		h.pass(silence)
		h.mustBeOpen()
	})
}

// A read that fails for another reason ends the stream with that error, which
// is not a timeout.
func TestAReadThatFailsEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	boom := errors.New("the database refused")
	for _, tc := range []struct {
		name  string
		after int // reads that succeed first
		run   func(h *harness)
	}{
		{"when opening", 0, func(*harness) {}},
		{"after an announcement", 1, func(h *harness) { h.wake() }},
		{"after the silence", 1, func(h *harness) { h.pass(silence) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				h.games.onRead = func(_ context.Context, n int) error {
					if n > tc.after {
						return boom
					}
					return nil
				}
				h.start("")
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
		h := open(t, list{1}, "")
		defer h.end()
		h.mustBeOpen()
		close(h.stopping)
		synctest.Wait()
		if err := h.result(); err != nil {
			t.Fatalf("the stream ended with %v, want no error", err)
		}
		h.watchEnded()
	})
}

func TestAStreamOpenedAfterStoppingIsRefused(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"", "a token"} {
		t.Run(fmt.Sprintf("last token %q", last), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				close(h.stopping)
				h.start(last)
				defer h.end()
				if err := h.result(); !errors.Is(err, liveness.ErrStopping) {
					t.Fatalf("the stream ended with %v, want ErrStopping", err)
				}
				h.expect()
				h.watchEnded()
			})
		})
	}
}

// A nil channel never closes: a server that is never stopped.
func TestANilStoppingChannelNeverEndsAStream(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.startWith(nil, "")
		defer h.end()
		h.pass(time.Minute)
		h.mustBeOpen()
	})
}

func TestTheCallersContextEndingEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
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
		h := setup(t, list{1})
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		h.ctx = ctx
		h.start("")
		defer h.end()
		h.pass(25 * time.Second)
		if err := h.result(); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("the stream ended with %v, want the context's error", err)
		}
		h.watchEnded()
	})
}

// A caller that goes away during a read is not a timeout of the read, at
// opening or later.
func TestTheCallerGoingDuringAReadIsNotATimeout(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after int // reads that answer before the one that blocks
		run   func(h *harness)
	}{
		{"the first read", 0, func(*harness) {}},
		{"a read after an announcement", 1, func(h *harness) { h.wake() }},
		{"a read after the silence", 1, func(h *harness) { h.pass(silence) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				h.games.onRead = func(ctx context.Context, n int) error {
					if n <= tc.after {
						return nil
					}
					return blockUntilDone(ctx, n)
				}
				h.start("")
				defer h.end()
				tc.run(h)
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
		})
	}
}

// A caller whose own deadline falls during a read is likewise not a timeout.
func TestTheCallersDeadlineDuringAReadIsNotATimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.games.onRead = blockUntilDone
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		h.ctx = ctx
		h.start("")
		defer h.end()
		h.pass(time.Second)
		err := h.result()
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, liveness.ErrReadTimeout) {
			t.Fatalf("the stream ended with %v, want the context's error and no timeout", err)
		}
	})
}

// ---- the sink ----

func TestAnErrorFromTheSinkEndsTheStreamWithThatError(t *testing.T) {
	t.Parallel()
	gone := errors.New("the transport has gone")
	for _, tc := range []struct {
		name   string
		last   string // "current" means the token of the list
		failOn string
		skip   int // how many of that kind are sent first
		run    func(h *harness)
	}{
		{"the first list", "", "waiting", 0, func(*harness) {}},
		{"the first heartbeat", "current", "heartbeat", 0, func(*harness) {}},
		{"a list after a change", "", "waiting", 1, func(h *harness) {
			h.games.set(list{1, 2})
			h.wake()
		}},
		{"a heartbeat after the silence", "", "heartbeat", 0, func(h *harness) { h.pass(silence) }},
		{"a list found after the silence", "", "waiting", 1, func(h *harness) {
			h.games.set(list{1, 2})
			h.pass(silence)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				last := tc.last
				if last == "current" {
					last = tokenFor(t, list{1})
				}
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
				h.start(last)
				defer h.end()
				tc.run(h)
				if err := h.result(); !errors.Is(err, gone) {
					t.Fatalf("the stream ended with %v, want the sink's error", err)
				}
				before := len(h.sent())
				h.notifier.wake()
				h.pass(time.Minute)
				if got := len(h.sent()); got != before {
					t.Errorf("%d messages followed the error", got-before)
				}
				h.watchEnded()
			})
		})
	}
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
		{"a read fails", func(h *harness) {
			h.games.onRead = func(context.Context, int) error { return errors.New("down") }
			h.notifier.wake()
		}},
		{"a read times out", func(h *harness) {
			h.games.onRead = blockUntilDone
			h.notifier.wake()
			time.Sleep(readLimit)
		}},
		{"the sink fails", func(h *harness) {
			h.sink.mu.Lock()
			h.sink.before = func(message) error { return errors.New("gone") }
			h.sink.mu.Unlock()
			h.games.set(list{1, 2})
			h.notifier.wake()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, list{1}, "")
				defer h.end()
				started, stopped := h.notifier.counts()
				if started != 1 || stopped != 0 {
					t.Fatalf("an open stream has begun %d watches and ended %d, want 1 and 0", started, stopped)
				}
				tc.do(h)
				synctest.Wait()
				_ = h.result()
				started, stopped = h.notifier.counts()
				if started != 1 || stopped != 1 {
					t.Errorf("the stream began %d watches and ended %d, want 1 and 1", started, stopped)
				}
			})
		})
	}
}

// The watch also ends for streams that fail while opening.
func TestTheWatchEndsWhenOpeningFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.games.onRead = func(context.Context, int) error { return errors.New("down") }
		h.start("")
		defer h.end()
		_ = h.result()
		started, stopped := h.notifier.counts()
		if started != stopped {
			t.Errorf("%d watches begun, %d ended", started, stopped)
		}
	})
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
