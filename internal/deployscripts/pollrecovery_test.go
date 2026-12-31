package deployscripts_test

import (
	"slices"
	"testing"
)

// The check's container has a fixed name, so one left behind would refuse the
// next: it is removed after any check that gives no answer.
func TestPollRemovesTheCheckContainerAfterNoAnswer(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "125")
	if res := p.look("releases"); res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if calls := p.eng.calls("rm "); !slices.Contains(calls, "rm --force nommie-staging-check") {
		t.Errorf("rm calls %v; want the check's container removed", calls)
	}
}
