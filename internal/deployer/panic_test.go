package deployer

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// A panic ends with 1. Go's own code for it is 2, which a poller of another
// version takes from check as "this version has no check", and deploys.
func TestAPanicEndsWithOneAndNotWithTheCodeOfAUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cmd := command{name: "check", run: func(context.Context, *call) error { panic("the fault of this test") }}
	if code := run(t.Context(), cmd, &call{name: "check", stdout: &stdout, stderr: &stderr}); code != 1 {
		t.Errorf("exit %d; want 1", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("standard output %q; want nothing", &stdout)
	}
	if !strings.Contains(stderr.String(), "the fault of this test") {
		t.Errorf("standard error does not give the fault: %q", &stderr)
	}
}
