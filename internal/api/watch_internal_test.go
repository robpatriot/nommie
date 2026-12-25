package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/liveness"
	"github.com/robpatriot/nommie/internal/storage"
)

// These tests are inside the package because what they check cannot be
// caused from outside it without waiting: a read that runs out of its time,
// and a message that fails to send.

func TestStreamErrorNamesWhatAStreamEndsWith(t *testing.T) {
	cause := errors.New("cause")
	tests := []struct {
		name string
		err  error
		want nommiev1.ErrorCode
	}{
		{"a read out of time", fmt.Errorf("%w: %w", liveness.ErrReadTimeout, context.DeadlineExceeded), nommiev1.ErrorCode_ERROR_CODE_TIMEOUT},
		{"a stopping server", liveness.ErrStopping, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE},
		{"no such game", fmt.Errorf("viewing game 7: %w", storage.ErrNoGame), nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var apiErr *apierror.Error
			if got := streamError(tt.err); !errors.As(got, &apiErr) || apiErr.Code != tt.want {
				t.Errorf("streamError(%v) = %v, want code %v", tt.err, got, tt.want)
			}
		})
	}
	if got := streamError(cause); got != cause {
		t.Errorf("an error with no name became %v", got)
	}
	if got := streamError(nil); got != nil {
		t.Errorf("no error became %v", got)
	}
}

func TestSendErrorTellsAGoneCallerFromAFault(t *testing.T) {
	if err := sendError(nil); err != nil {
		t.Errorf("a message that was sent gave %v", err)
	}
	gone := sendError(connect.NewError(connect.CodeUnknown, io.ErrClosedPipe))
	if !errors.Is(gone, errPageGone) || !errors.Is(gone, io.ErrClosedPipe) {
		t.Errorf("a failed write gave %v, want the caller gone and the cause kept", gone)
	}
	fault := sendError(connect.NewError(connect.CodeInternal, errors.New("marshal message")))
	if errors.Is(fault, errPageGone) {
		t.Errorf("a message that could not be encoded was taken for a caller that had gone")
	}
}

// A level-recording handler: the tests ask only how a call was logged.
type levels struct{ seen map[string]slog.Level }

func (l levels) Enabled(context.Context, slog.Level) bool { return true }
func (l levels) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l levels) WithGroup(string) slog.Handler            { return l }
func (l levels) Handle(_ context.Context, r slog.Record) error {
	l.seen[r.Message] = r.Level
	return nil
}

func TestAMessageThatCouldNotBeSentIsACancelledCall(t *testing.T) {
	log := levels{seen: map[string]slog.Level{}}
	in := NewInterceptor(slog.New(log), nil, 1, 1)
	err := in.fail(t.Context(), connect.Spec{Procedure: "/x"}, sendError(io.ErrClosedPipe))
	if connect.CodeOf(err) != connect.CodeCanceled {
		t.Errorf("answered %v, want canceled", err)
	}
	if len(log.seen) != 1 || log.seen["call cancelled"] != slog.LevelInfo {
		t.Errorf("logged %v, want one line at info saying the call was cancelled", log.seen)
	}
}
