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
	// InvalidArgument: the request itself is malformed.
	InvalidArgument
	// PermissionDenied: the caller is not someone who may do this.
	PermissionDenied
	NotFound
	// Conflict: the request was based on a state that has since changed.
	Conflict
	// RuleViolation: the rules of the game, or of the site, refuse the
	// action as things stand.
	RuleViolation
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
	case nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR,
		nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR,
		nommiev1.ErrorCode_ERROR_CODE_NAME_HIDDEN_CHARACTER,
		nommiev1.ErrorCode_ERROR_CODE_NAME_STACKED_MARKS:
		return InvalidArgument
	case nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND,
		nommiev1.ErrorCode_ERROR_CODE_USER_NOT_FOUND:
		return NotFound
	case nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT:
		return Conflict
	case nommiev1.ErrorCode_ERROR_CODE_NOT_HOST,
		nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN,
		nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED,
		nommiev1.ErrorCode_ERROR_CODE_GAME_LOCKED,
		nommiev1.ErrorCode_ERROR_CODE_WRONG_JOIN_CODE:
		return PermissionDenied
	case nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
		nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN,
		nommiev1.ErrorCode_ERROR_CODE_BID_NOT_ALLOWED,
		nommiev1.ErrorCode_ERROR_CODE_CARD_NOT_IN_HAND,
		nommiev1.ErrorCode_ERROR_CODE_MUST_FOLLOW_SUIT,
		nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME,
		nommiev1.ErrorCode_ERROR_CODE_GAME_OVER,
		nommiev1.ErrorCode_ERROR_CODE_NO_SEAT_TO_TAKE_BACK,
		nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED,
		nommiev1.ErrorCode_ERROR_CODE_GAME_FULL,
		nommiev1.ErrorCode_ERROR_CODE_FREE_SEAT_AVAILABLE,
		nommiev1.ErrorCode_ERROR_CODE_SEAT_NOT_AI,
		nommiev1.ErrorCode_ERROR_CODE_CANNOT_REMOVE_SELF,
		nommiev1.ErrorCode_ERROR_CODE_CANNOT_REVOKE_OWN_ADMIN,
		nommiev1.ErrorCode_ERROR_CODE_CANNOT_START,
		nommiev1.ErrorCode_ERROR_CODE_AI_NOT_OFFERED,
		nommiev1.ErrorCode_ERROR_CODE_CLIENT_TOO_OLD,
		nommiev1.ErrorCode_ERROR_CODE_TOO_MANY_GAMES:
		return RuleViolation
	}
	return Internal
}
