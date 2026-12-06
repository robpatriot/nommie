// Package apierror holds the one error type the API answers with. Code that
// knows what went wrong returns one; everything else wraps its error as
// usual, and the API's interceptor answers that as an internal fault.
//
// The engine is the exception: it returns its own rule errors, which the API
// translates.
package apierror

import (
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// A Category is the broad kind of an error. It decides the transport's
// status, so that no caller chooses one.
type Category uint8

const (
	Unauthenticated Category = iota + 1
	RateLimited
	Unavailable
	Timeout
	Internal
)

// Error is an error with a code the page can act on.
type Error struct {
	Code nommiev1.ErrorCode
	// Params are the named values the code's message needs. The definition
	// of each code lists its parameters.
	Params map[string]string
	// cause is the error underneath, for the logs. It is never sent.
	cause error
}

// New returns an error with the code and the parameters, given as names and
// values in turn.
func New(code nommiev1.ErrorCode, params ...string) *Error {
	return Wrap(nil, code, params...)
}

// Wrap returns an error with the code that keeps cause for the logs.
func Wrap(cause error, code nommiev1.ErrorCode, params ...string) *Error {
	if len(params)%2 != 0 {
		panic("apierror: a parameter has a name and no value")
	}
	e := &Error{Code: code, cause: cause}
	if len(params) > 0 {
		e.Params = make(map[string]string, len(params)/2)
		for i := 0; i < len(params); i += 2 {
			e.Params[params[i]] = params[i+1]
		}
	}
	return e
}

func (e *Error) Error() string {
	if e.cause == nil {
		return e.Code.String()
	}
	return e.Code.String() + ": " + e.cause.Error()
}

func (e *Error) Unwrap() error { return e.cause }

// Category returns the kind of the error.
func (e *Error) Category() Category { return CategoryOf(e.Code) }

// CategoryOf returns the category a code belongs to. A code that is not
// defined is an internal fault.
func CategoryOf(code nommiev1.ErrorCode) Category {
	switch code {
	case nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED:
		return Unauthenticated
	case nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED:
		return RateLimited
	case nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE:
		return Unavailable
	case nommiev1.ErrorCode_ERROR_CODE_TIMEOUT:
		return Timeout
	case nommiev1.ErrorCode_ERROR_CODE_INTERNAL, nommiev1.ErrorCode_ERROR_CODE_UNSPECIFIED:
		return Internal
	}
	return Internal
}
