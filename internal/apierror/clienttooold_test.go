package apierror_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/apierror"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// CLIENT_TOO_OLD belongs to the category RuleViolation.
func TestClientTooOldIsARuleViolation(t *testing.T) {
	if got := apierror.CategoryOf(nommiev1.ErrorCode_ERROR_CODE_CLIENT_TOO_OLD); got != apierror.RuleViolation {
		t.Errorf("CategoryOf(CLIENT_TOO_OLD) = %v, want RuleViolation (%v)", got, apierror.RuleViolation)
	}
}
