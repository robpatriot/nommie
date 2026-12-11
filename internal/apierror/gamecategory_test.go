package apierror_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// The category of each code of the two tables in docs/api.md "Errors": the
// first table gives the transport's code to each category, and the second puts
// the engine's refusals in the one that is "the rules refuse the action as
// things stand".
func TestCategoryOfEachCodeOfTheGameService(t *testing.T) {
	cases := map[nommiev1.ErrorCode]apierror.Category{
		nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR: apierror.InvalidArgument,
		nommiev1.ErrorCode_ERROR_CODE_INVALID_CURSOR:   apierror.InvalidArgument,
		nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND:   apierror.NotFound,
		nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT: apierror.Conflict,
		nommiev1.ErrorCode_ERROR_CODE_NOT_HOST:         apierror.PermissionDenied,
		nommiev1.ErrorCode_ERROR_CODE_NOT_SEATED:       apierror.PermissionDenied,

		nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH:       apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_OUT_OF_TURN:          apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_BID_NOT_ALLOWED:      apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_CARD_NOT_IN_HAND:     apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_MUST_FOLLOW_SUIT:     apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_NOT_IN_PREGAME:       apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_GAME_OVER:            apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_NO_SEAT_TO_TAKE_BACK: apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_ALREADY_SEATED:       apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_GAME_FULL:            apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_FREE_SEAT_AVAILABLE:  apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_SEAT_NOT_AI:          apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_CANNOT_REMOVE_SELF:   apierror.RuleViolation,
		nommiev1.ErrorCode_ERROR_CODE_CANNOT_START:         apierror.RuleViolation,
	}
	for code, want := range cases {
		if got := apierror.CategoryOf(code); got != want {
			t.Errorf("CategoryOf(%v) = %v, want %v", code, got, want)
		}
		if got := apierror.New(code).Category(); got != want {
			t.Errorf("New(%v).Category() = %v, want %v", code, got, want)
		}
	}
}

// Only the codes the table gives to INTERNAL are internal faults: a code added
// to the definitions and left out of CategoryOf would be answered as one.
func TestNoDefinedCodeIsAnInternalFaultButInternal(t *testing.T) {
	for number, name := range nommiev1.ErrorCode_name {
		code := nommiev1.ErrorCode(number)
		if code == nommiev1.ErrorCode_ERROR_CODE_INTERNAL || code == nommiev1.ErrorCode_ERROR_CODE_UNSPECIFIED {
			continue
		}
		if got := apierror.CategoryOf(code); got == apierror.Internal {
			t.Errorf("%s has no category of its own: it would be answered as a fault", name)
		}
	}
}

func TestCategoriesOfTheGameCodesAreNotThoseOfTheEarlierOnes(t *testing.T) {
	for _, code := range []nommiev1.ErrorCode{
		nommiev1.ErrorCode_ERROR_CODE_UNAUTHENTICATED,
		nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED,
		nommiev1.ErrorCode_ERROR_CODE_SERVICE_UNAVAILABLE,
		nommiev1.ErrorCode_ERROR_CODE_TIMEOUT,
	} {
		for _, game := range []nommiev1.ErrorCode{
			nommiev1.ErrorCode_ERROR_CODE_VALIDATION_ERROR,
			nommiev1.ErrorCode_ERROR_CODE_GAME_NOT_FOUND,
			nommiev1.ErrorCode_ERROR_CODE_VERSION_CONFLICT,
			nommiev1.ErrorCode_ERROR_CODE_NOT_HOST,
			nommiev1.ErrorCode_ERROR_CODE_PHASE_MISMATCH,
		} {
			if apierror.CategoryOf(code) == apierror.CategoryOf(game) {
				t.Errorf("%v and %v share a category", code, game)
			}
		}
	}
}
