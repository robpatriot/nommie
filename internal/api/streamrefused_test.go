package api_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// A stream refused before it is admitted logs no "stream opened" line: not
// when the caller is signed out, not when the caller is over the limit, and
// not when the session could not be looked up.
func TestARefusedStreamLogsNoStreamOpenedLine(t *testing.T) {
	cases := []struct {
		name     string
		limit    ratelimit.Limit
		identify bool
		calls    int
	}{
		{"signed out", roomy, true, 1},
		{"over the limit", slow(1), true, 2},
		{"session not looked up", roomy, false, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			logs := &sink{}
			identify := signedOutOnly(t).Middleware
			if !c.identify {
				identify = nil
			}
			srv := serveStream(t, unreachableStream(t), api.NewInterceptor(slogTo(logs)),
				through(slogTo(logs), c.limit, ratelimit.Proxies{}, identify))
			for range c.calls {
				if _, err := callStream(t, srv.URL, srv.Client(), nil); err == nil {
					t.Fatal("the stream ended without an error")
				}
			}
			for _, l := range logs.all() {
				if l.msg == "stream opened" {
					t.Errorf("a refused stream logged %v", l)
				}
			}
			if len(logs.about(getMe)) != c.calls {
				t.Errorf("%d lines name the procedure, want one refusal for each of %d streams", len(logs.about(getMe)), c.calls)
			}
		})
	}
}

// A unary call, refused or not, logs no "stream opened" line.
func TestARefusedUnaryCallLogsNoStreamOpenedLine(t *testing.T) {
	logs := &sink{}
	srv := serveUnary(t, unreachable(t), api.NewInterceptor(slogTo(logs)),
		through(slogTo(logs), roomy, ratelimit.Proxies{}, signedOutOnly(t).Middleware))
	if _, err := callUnary(t, srv.URL, srv.Client(), nil); err == nil {
		t.Fatal("the call succeeded")
	}
	for _, l := range logs.all() {
		if l.msg == "stream opened" {
			t.Errorf("a unary call logged %v", l)
		}
	}
}
