package userstream_test

import (
	"testing"
	"testing/synctest"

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
			if len(all) != 2 || all[0] != accountMessage(paused(1500)) {
				t.Fatalf("last token %q: sent %v, want the account and then one message", last, all)
			}
			want := waiting(list{1}, token)
			if last == token {
				want = beat(token)
			}
			if all[1] != want {
				t.Errorf("last token %q: the second message was %v, want %v", last, all[1], want)
			}
			// Nothing more is sent until something changes.
			h.wake()
			if got := h.sink.messages(); len(got) != 2 {
				t.Errorf("last token %q: sent %v after a wake-up with no change", last, got)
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

// Both changed and unannounced: both are sent ten seconds after the last
// message, with no heartbeat, and the next silence is a heartbeat of the new
// list.
func TestAListAndAnAccountFoundAtTheSilenceAreBothSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := open(t, list{1}, "")
		defer h.end()
		first := h.sent()[0]
		h.games.set(list{1, 2})
		h.accounts.set(renamed("Alex"))
		h.pass(silence - justUnder)
		h.expect(first)
		h.pass(justUnder)
		got := h.sent()
		if len(got) != 3 {
			t.Fatalf("sent %v, want the list, then the new list and account", got)
		}
		// The two may come in either order.
		sentList, sentAccount := got[1], got[2]
		if sentList.kind == "account" {
			sentList, sentAccount = sentAccount, sentList
		}
		if sentList != waiting(list{1, 2}, sentList.token) || sentAccount != accountMessage(renamed("Alex")) {
			t.Fatalf("sent %v, want the new list and the new account", got)
		}
		if sentList.token == first.token {
			t.Errorf("the new list has the old token %q", first.token)
		}
		h.pass(silence - justUnder)
		h.expect(got...)
		h.pass(justUnder)
		h.expect(append(got, beat(sentList.token))...)
	})
}
