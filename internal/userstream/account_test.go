package userstream_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

func renamed(name string) storage.Account {
	return storage.Account{ID: playerID, DisplayName: name}
}

func paused(ms int32) storage.Account {
	a := renamed("Sam")
	a.Settings.PauseMs = ms
	return a
}

// The account is the first message of every stream, whatever the caller holds.
func TestTheAccountIsTheFirstMessageWhateverTheToken(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		token := tokenFor(t, list{1})
		for _, last := range []string{"", "junk", token} {
			h := setup(t, list{1})
			h.accounts.set(paused(1500))
			h.start(last)
			all := h.sink.messages()
			if len(all) < 2 || all[0] != accountMessage(paused(1500)) {
				t.Fatalf("last token %q: sent %v, want the account first", last, all)
			}
			want := "waiting"
			if last == token {
				want = "heartbeat"
			}
			if all[1].kind != want {
				t.Errorf("last token %q: the second message was %v, want a %s", last, all[1], want)
			}
			h.end()
		}
	})
}

// A wake-up that finds the account changed sends it, and sends no list.
func TestAWakeUpAfterAChangeOfAccountSendsTheAccount(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()
		h.accounts.set(renamed("Alex"))
		h.wake()
		all := h.sink.messages()
		if len(all) != 3 || all[2] != accountMessage(renamed("Alex")) || all[1] != first[0] {
			t.Fatalf("sent %v, want the account, the list and the new account", all)
		}
		h.accounts.set(paused(0))
		h.wake()
		all = h.sink.messages()
		if len(all) != 4 || all[3] != accountMessage(paused(0)) {
			t.Fatalf("sent %v, want a fourth message, the changed settings", all)
		}
	})
}

// A wake-up that finds the account unchanged sends no account.
func TestAWakeUpWithTheAccountUnchangedSendsNoAccount(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		before := h.sink.messages()
		reads := h.accounts.reads
		for range 3 {
			h.wake()
		}
		if got := h.sink.messages(); len(got) != len(before) {
			t.Fatalf("sent %v after wake-ups that changed nothing, want %v", got, before)
		}
		h.accounts.mu.Lock()
		got := h.accounts.reads
		h.accounts.mu.Unlock()
		if got <= reads {
			t.Errorf("the account was read %d times, and still %d after three wake-ups", reads, got)
		}
	})
}

// An account that changed and changed back before the read sends nothing.
func TestAnAccountThatChangedAndChangedBackSendsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		before := h.sink.messages()
		h.accounts.set(renamed("Alex"))
		h.accounts.set(renamed("Sam"))
		h.wake()
		if got := h.sink.messages(); len(got) != len(before) {
			t.Fatalf("sent %v, want %v", got, before)
		}
	})
}

// A wake-up for the account alone sends no list, and a later heartbeat still
// names the list.
func TestAChangeOfAccountDoesNotChangeTheListsToken(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1, 2}, "")
		defer h.end()
		token := h.sent()[0].token
		h.accounts.set(renamed("Alex"))
		h.wake()
		h.pass(silence)
		got := h.sent()
		if len(got) != 3 || got[1].kind != "account" || got[2] != beat(token) {
			t.Fatalf("sent %v, want the list, the account and a heartbeat of the list's token", got)
		}
	})
}

// An account change whose announcement was lost is sent after the silence,
// and no heartbeat goes with it.
func TestALostAccountAnnouncementIsFoundAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()[0]
		h.accounts.set(renamed("Alex"))
		h.pass(silence - justUnder)
		h.expect(first)
		h.pass(justUnder)
		h.expect(first, accountMessage(renamed("Alex")))
	})
}

// After the account found at the silence, the next silence is a heartbeat.
func TestAHeartbeatFollowsTheAccountFoundAtTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		token := h.sent()[0].token
		h.accounts.set(renamed("Alex"))
		h.pass(silence)
		h.pass(silence - justUnder)
		if n := len(h.sink.messages()); n != 3 {
			t.Fatalf("%d messages sent, want 3", n)
		}
		h.pass(justUnder)
		all := h.sink.messages()
		if len(all) != 4 || all[3] != beat(token) {
			t.Fatalf("sent %v, want a heartbeat last", all)
		}
	})
}

// Both changed and unannounced: both are sent, no heartbeat.
func TestAListAndAnAccountFoundAtTheSilenceAreBothSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.games.set(list{1, 2})
		h.accounts.set(renamed("Alex"))
		h.pass(silence)
		got := h.sent()
		if len(got) != 3 {
			t.Fatalf("sent %v, want the list, then the new list and account", got)
		}
		kinds := map[string]int{got[1].kind: 1}
		kinds[got[2].kind]++
		if kinds["waiting"] != 1 || kinds["account"] != 1 {
			t.Fatalf("sent %v, want one list and one account", got)
		}
	})
}

// Neither changed: a heartbeat, as before.
func TestNothingChangedIsAHeartbeatAfterTheSilence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()[0]
		h.pass(silence)
		h.expect(first, beat(first.token))
	})
}

// A read of the account that fails ends the stream with its error.
func TestAFailedReadOfTheAccountEndsTheStreamWithItsError(t *testing.T) {
	t.Parallel()
	boom := errors.New("the database refused")
	for _, tc := range []struct {
		name  string
		after int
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
				h.accounts.onRead = func(_ context.Context, n int) error {
					if n > tc.after {
						return boom
					}
					return nil
				}
				h.start("")
				defer h.end()
				tc.run(h)
				err := h.result()
				if !errors.Is(err, boom) || errors.Is(err, liveness.ErrReadTimeout) {
					t.Fatalf("the stream ended with %v, want the read's error", err)
				}
				h.watchEnded()
			})
		})
	}
}

// A failed read at opening sends nothing.
func TestAFailedAccountReadWhenOpeningSendsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := setup(t, list{1})
		h.accounts.onRead = func(context.Context, int) error { return errors.New("down") }
		h.start("")
		defer h.end()
		_ = h.result()
		if got := h.sink.messages(); len(got) != 0 {
			t.Fatalf("sent %v, want nothing", got)
		}
	})
}

// A read of the account that outlasts three seconds is the read's timeout.
func TestAnAccountReadThatOutlastsThreeSecondsEndsTheStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after int
		run   func(h *harness)
	}{
		{"when opening", 0, func(*harness) {}},
		{"after the silence", 1, func(h *harness) { h.pass(silence) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := setup(t, list{1})
				h.accounts.onRead = func(ctx context.Context, n int) error {
					if n <= tc.after {
						return nil
					}
					return blockUntilDone(ctx, n)
				}
				h.start("")
				defer h.end()
				tc.run(h)
				h.pass(readLimit)
				err := h.result()
				if !errors.Is(err, liveness.ErrReadTimeout) {
					t.Fatalf("the stream ended with %v, want ErrReadTimeout", err)
				}
				h.watchEnded()
			})
		})
	}
}

// The account is read for the stream's own person.
func TestTheAccountIsReadForTheStreamsPlayer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		h.accounts.mu.Lock()
		defer h.accounts.mu.Unlock()
		if h.accounts.gotWho != playerID {
			t.Errorf("the account read was for %d, want %d", h.accounts.gotWho, playerID)
		}
	})
}
