package apierror_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

func TestCategoryOfEachCode(t *testing.T) {
	cases := map[nommiev1.ErrorCode]apierror.Category{
		nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED:     apierror.Unauthenticated,
		nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED:        apierror.RateLimited,
		nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE: apierror.Unavailable,
		nommiev1.ErrorCode_ERROR_CODE_TIMEOUT:             apierror.Timeout,
		nommiev1.ErrorCode_ERROR_CODE_INTERNAL:            apierror.Internal,
	}
	for code, want := range cases {
		if got := apierror.CategoryOf(code); got != want {
			t.Errorf("CategoryOf(%v) = %v, want %v", code, got, want)
		}
	}
}

func TestEachCodeHasItsOwnCategory(t *testing.T) {
	seen := map[apierror.Category]nommiev1.ErrorCode{}
	for code := range cases() {
		c := apierror.CategoryOf(code)
		if other, dup := seen[c]; dup {
			t.Errorf("%v and %v share the category %v", code, other, c)
		}
		seen[c] = code
	}
}

func cases() map[nommiev1.ErrorCode]struct{} {
	return map[nommiev1.ErrorCode]struct{}{
		nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED:     {},
		nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED:        {},
		nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE: {},
		nommiev1.ErrorCode_ERROR_CODE_TIMEOUT:             {},
		nommiev1.ErrorCode_ERROR_CODE_INTERNAL:            {},
	}
}

func TestAnUndefinedCodeIsAnInternalFault(t *testing.T) {
	for _, code := range []nommiev1.ErrorCode{99, -1, 1000} {
		if got := apierror.CategoryOf(code); got != apierror.Internal {
			t.Errorf("CategoryOf(%d) = %v, want internal", code, got)
		}
	}
}

func TestNewKeepsCodeAndParams(t *testing.T) {
	e := apierror.New(nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED, "retry_after", "7", "other", "x")
	if e.Code != nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED {
		t.Errorf("Code = %v", e.Code)
	}
	if len(e.Params) != 2 || e.Params["retry_after"] != "7" || e.Params["other"] != "x" {
		t.Errorf("Params = %v", e.Params)
	}
	if e.Category() != apierror.RateLimited {
		t.Errorf("Category = %v", e.Category())
	}
	if errors.Unwrap(e) != nil {
		t.Errorf("New holds a cause: %v", errors.Unwrap(e))
	}
}

func TestNewWithoutParams(t *testing.T) {
	e := apierror.New(nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	if len(e.Params) != 0 {
		t.Errorf("Params = %v, want none", e.Params)
	}
}

func TestWrapKeepsTheCause(t *testing.T) {
	cause := errors.New("the database is down")
	e := apierror.Wrap(cause, nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE)
	if !errors.Is(e, cause) {
		t.Error("the cause is not found through the error")
	}
	if e.Category() != apierror.Unavailable {
		t.Errorf("Category = %v", e.Category())
	}
	if e.Error() == "" {
		t.Error("an empty message")
	}
}

func TestAnErrorIsFoundThroughWrapping(t *testing.T) {
	inner := apierror.New(nommiev1.ErrorCode_ERROR_CODE_TIMEOUT)
	wrapped := fmt.Errorf("loading: %w", inner)
	var got *apierror.Error
	if !errors.As(wrapped, &got) || got != inner {
		t.Error("errors.As did not find the *apierror.Error")
	}
}
