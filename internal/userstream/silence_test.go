package userstream_test

import (
	"testing"
	"testing/synctest"
	"time"
)

// The ten seconds of silence run from the last message. A wake-up that finds no
// change sends nothing and leaves the heartbeat due when it was; a list or an
// account puts it off to ten seconds after itself.
func TestOnlyAMessageRestartsTheSilence(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(h *harness)
		kind   string // of the message the change brings
	}{
		{"a list", func(h *harness) { h.games.set(list{1, 2}) }, "waiting"},
		{"an account", func(h *harness) { h.accounts.set(renamed("Alex")) }, "account"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := open(t, list{1}, "")
				defer h.end()
				first := h.sent()[0]
				h.pass(6 * time.Second)
				for range 3 {
					h.wake()
				}
				h.expect(first)
				h.pass(4*time.Second - justUnder)
				h.expect(first)
				h.pass(justUnder)
				h.expect(first, beat(first.token))

				h.pass(6 * time.Second)
				tc.change(h)
				h.wake()
				got := h.sent()
				if len(got) != 3 || got[2].kind != tc.kind {
					t.Fatalf("sent %v, want one more message, of kind %q", got, tc.kind)
				}
				// The token of the list now held.
				token := first.token
				if got[2].kind == "waiting" {
					token = got[2].token
				}
				h.pass(silence - justUnder)
				h.expect(got...)
				h.pass(justUnder)
				h.expect(append(got, beat(token))...)
			})
		})
	}
}
