package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/apierror"
	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
	"github.com/robpatriot/nommie/internal/storage"
	"github.com/robpatriot/nommie/internal/trace"
)

// RetryAfterParam is the parameter of a rate-limited error that holds the
// whole seconds to wait.
const RetryAfterParam = "retry_after"

// callTimeout is how long a unary call may take. A call does a few small
// statements, so one that takes this long is waiting on a database that has
// stopped answering, and each call left waiting holds a connection the
// others need. A stream has no limit: it is meant to stay open.
const callTimeout = 3 * time.Second

// An Interceptor stands around every call and stream of the API. Before one
// runs it refuses a caller over the rate limit, refuses a page built for an
// older API than this build serves, requires a signed-in user,
// refuses a request in which a choice was left unspecified, and gives a
// unary call its time limit. After, it
// turns whatever error came back, or a panic, into the one shape of error
// response, and logs it once. No handler builds an error response.
//
// The requests the transport refuses itself never reach it: a body that
// cannot be decoded or is too large, an unknown path. Those answers carry
// the transport's code and no detail.
type Interceptor struct {
	log *slog.Logger
}

// NewInterceptor returns an interceptor. Serve its calls through LimitCalls.
func NewInterceptor(log *slog.Logger) *Interceptor {
	return &Interceptor{log: log}
}

type overLimitKey struct{}

// LimitCalls returns a handler that counts each request against limit. One
// within it goes through identify, which works out its user, to calls. One
// over it goes straight to calls, marked for the Interceptor to refuse: the
// refusal then has the shape of every other error, and no session was
// looked up for it.
func LimitCalls(limit *ratelimit.ByAddress, identify func(http.Handler) http.Handler, calls http.Handler) http.Handler {
	identified := identify(calls)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, wait := limit.Check(r)
		if ok {
			identified.ServeHTTP(w, r)
			return
		}
		calls.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), overLimitKey{}, wait)))
	})
}

func (i *Interceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		var res connect.AnyResponse
		err := i.guard(ctx, req.Spec(), req.Header(), func() error {
			if err := checkRequest(req.Any()); err != nil {
				return err
			}
			var err error
			res, err = next(ctx, req)
			return err
		})
		if err != nil {
			return nil, err
		}
		return res, nil
	}
}

// WrapStreamingClient does nothing: the server makes no calls.
func (i *Interceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (i *Interceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		return i.guard(ctx, conn.Spec(), conn.RequestHeader(), func() error {
			// Which process holds a stream is otherwise visible only in the
			// line logged when it closes.
			i.log.InfoContext(ctx, "stream opened", "procedure", conn.Spec().Procedure)
			return next(ctx, checkedConn{conn})
		})
	}
}

// A checkedConn checks each request a stream receives as a unary call's is
// checked before its handler runs.
type checkedConn struct {
	connect.StreamingHandlerConn
}

func (c checkedConn) Receive(msg any) error {
	if err := c.StreamingHandlerConn.Receive(msg); err != nil {
		// A stream's request is read inside the call, so what the transport
		// refuses by itself arrives here, where a unary call's never does.
		if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeResourceExhausted {
			return transportRefusal{err}
		}
		return err
	}
	return checkRequest(msg)
}

// A transportRefusal is the transport's own answer to a request it could not
// read. It is sent as it is.
type transportRefusal struct {
	error
}

// errPageGone marks a message that could not be sent on a stream. Whoever
// held the other end has gone.
var errPageGone = errors.New("the stream's caller has gone")

// guard runs a call if its caller may make it, and returns the error to
// answer with, if any.
func (i *Interceptor) guard(ctx context.Context, spec connect.Spec, header http.Header, call func() error) (answer error) {
	defer func() {
		panicked := recover()
		if panicked == nil {
			return
		}
		// A handler panics with this value to abort a response on purpose.
		if panicked == http.ErrAbortHandler {
			panic(panicked)
		}
		i.log.ErrorContext(ctx, "call panicked",
			"procedure", spec.Procedure,
			"code", nommiev1.ErrorCode_ERROR_CODE_INTERNAL.String(),
			"panic", fmt.Sprint(panicked),
			"stack", string(debug.Stack()),
		)
		answer = response(ctx, apierror.New(nommiev1.ErrorCode_ERROR_CODE_INTERNAL))
	}()

	err := admit(ctx, header)
	if err == nil {
		err = call()
	}
	if err == nil {
		return nil
	}
	return i.fail(ctx, spec, err)
}

// admit returns the error that refuses the caller, or nil.
//
// The rate limit comes first, as the cheapest refusal. A page that is too old
// is refused before the session is looked at: it must reload whether or not
// anyone is signed in, and told to sign in first it would only be refused
// after.
func admit(ctx context.Context, header http.Header) error {
	if wait, over := ctx.Value(overLimitKey{}).(time.Duration); over {
		return apierror.New(nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
			RetryAfterParam, strconv.Itoa(ratelimit.RetryAfterSeconds(wait)))
	}
	if sent, _ := ClientCompatibility(header); sent < compatibility.Number {
		return apierror.New(nommiev1.ErrorCode_ERROR_CODE_CLIENT_TOO_OLD,
			"sent", strconv.Itoa(sent), "required", strconv.Itoa(compatibility.Number))
	}
	_, err := auth.UserFrom(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrSignedOut):
		return apierror.New(nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	default:
		// The session could not be looked up, and may well be valid.
		return apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE)
	}
}

// fail logs the error a call ended with and returns the response for it.
func (i *Interceptor) fail(ctx context.Context, spec connect.Spec, err error) error {
	// The caller went away, so nobody reads the answer. It is no fault.
	cancelled := errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled)
	if cancelled || errors.Is(err, errPageGone) {
		i.log.InfoContext(ctx, "call cancelled", "procedure", spec.Procedure)
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	}
	var refusal transportRefusal
	if errors.As(err, &refusal) {
		i.log.InfoContext(ctx, "call refused by the transport",
			"procedure", spec.Procedure, "error", err.Error())
		return refusal.error
	}

	var apiErr *apierror.Error
	switch {
	case errors.As(err, &apiErr):
	// Only the call's own deadline is a timeout. A step inside the call
	// that ran out of its own time is a fault like any other. A step the
	// call cancelled because its deadline passed ended for that deadline.
	case errors.Is(ctx.Err(), context.DeadlineExceeded) &&
		(errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)):
		apiErr = apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_TIMEOUT)
	// The call may well succeed once the database is back, so the caller is
	// told to wait, not that the server is at fault.
	case storage.Unreachable(err):
		apiErr = apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE)
	default:
		apiErr = apierror.Wrap(err, nommiev1.ErrorCode_ERROR_CODE_INTERNAL)
	}

	level := slog.LevelInfo
	switch apiErr.Category() {
	case apierror.Internal:
		level = slog.LevelError
	case apierror.Unavailable, apierror.Timeout:
		level = slog.LevelWarn
	case apierror.Unauthenticated, apierror.RateLimited, apierror.InvalidArgument,
		apierror.PermissionDenied, apierror.NotFound, apierror.Conflict, apierror.RuleViolation:
	}
	i.log.Log(ctx, level, "call failed",
		"procedure", spec.Procedure,
		"code", apiErr.Code.String(),
		"error", err.Error(),
	)
	return response(ctx, apiErr)
}

// response returns the error as the transport sends it. It holds the code,
// the parameters and the trace id, and nothing of the cause.
func response(ctx context.Context, apiErr *apierror.Error) *connect.Error {
	code := apiErr.Code
	if code == nommiev1.ErrorCode_ERROR_CODE_UNSPECIFIED {
		code = nommiev1.ErrorCode_ERROR_CODE_INTERNAL
	}
	answer := connect.NewError(transportCode(apierror.CategoryOf(code)), errors.New(code.String()))
	detail, err := connect.NewErrorDetail(&nommiev1.ErrorDetail{
		Code:    code,
		Params:  apiErr.Params,
		TraceId: trace.ID(ctx),
	})
	if err != nil {
		// Encoding a message of this program's own cannot fail.
		panic(fmt.Sprintf("api: encoding an error detail: %v", err))
	}
	answer.AddDetail(detail)
	return answer
}

// transportCode returns the transport's status for a category.
func transportCode(category apierror.Category) connect.Code {
	switch category {
	case apierror.Unauthenticated:
		return connect.CodeUnauthenticated
	case apierror.RateLimited:
		return connect.CodeResourceExhausted
	case apierror.Unavailable:
		return connect.CodeUnavailable
	case apierror.Timeout:
		return connect.CodeDeadlineExceeded
	case apierror.Internal:
		return connect.CodeInternal
	case apierror.InvalidArgument:
		return connect.CodeInvalidArgument
	case apierror.PermissionDenied:
		return connect.CodePermissionDenied
	case apierror.NotFound:
		return connect.CodeNotFound
	case apierror.Conflict:
		return connect.CodeAborted
	case apierror.RuleViolation:
		return connect.CodeFailedPrecondition
	}
	return connect.CodeInternal
}
