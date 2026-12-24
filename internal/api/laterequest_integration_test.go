//go:build integration

package api_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// lateStream is a stream whose request did not arrive in time.
type lateStream struct{ specOnly }

func (lateStream) Receive(any) error {
	return connect.NewError(connect.CodeDeadlineExceeded, errors.New("reading the request: i/o timeout"))
}

func TestAStreamWhoseRequestIsLateIsRefusedByTheTransport(t *testing.T) {
	t.Parallel()
	a := newAccounts(t, nil)
	token, _ := a.signIn("sub-late", "late@example.test", "Late")
	logs := &sink{}
	stream := newInterceptor(slogTo(logs)).WrapStreamingHandler(func(_ context.Context, conn connect.StreamingHandlerConn) error {
		return conn.Receive(&nommiev1.GetMeRequest{})
	})

	err := stream(signedInContext(t, a, token), lateStream{})

	var ce *connect.Error
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want a connect error", err)
	}
	if ce.Code() != connect.CodeDeadlineExceeded {
		t.Errorf("code = %v, want deadline_exceeded", ce.Code())
	}
	if n := len(ce.Details()); n != 0 {
		t.Errorf("%d details, want none", n)
	}
	refusals := 0
	for _, l := range logs.all() {
		switch l.msg {
		case "call refused by the transport":
			refusals++
			if l.level != slog.LevelInfo {
				t.Errorf("logged at %v, want info", l.level)
			}
		case "call failed":
			t.Errorf("the late request is logged as a failed call: %v", l)
		}
		if l.level > slog.LevelInfo {
			t.Errorf("a line above info: %v", l)
		}
	}
	if refusals != 1 {
		t.Errorf("%d lines say the transport refused the call, want 1: %v", refusals, logs.all())
	}
}
