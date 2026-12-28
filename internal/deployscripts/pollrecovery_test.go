package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A poller remembers which images it has pulled. When one is pruned from the
// host before its check, the poller pulls it again and goes on.
func TestPollLoopPullsAPrunedDeployerAgain(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "0")
	p.eng.set("DOCKER_CHECK_PRUNED", "1")
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	if !waitFor(15*time.Second, func() bool { return len(p.eng.calls("start ")) == 1 }) {
		t.Fatalf("nothing was deployed after the image was pruned; log %q", b.log())
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 2 {
		t.Errorf("pulls %v; want the deployer pulled a second time", pulls)
	}
}

// A hold is logged even when the one before it, since lifted, was for the
// same reason.
func TestPollLoopLogsASecondHoldForTheSameReason(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	p.eng.set("DOCKER_CHECK_OUT", "SITE_BACKENDS is missing")
	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1")
	holds := func() int { return strings.Count(b.log(), "held: v2027.3.1 needs: SITE_BACKENDS is missing") }
	if !waitFor(15*time.Second, func() bool { return holds() == 1 }) {
		t.Fatalf("no hold was logged; log %q", b.log())
	}
	if res := p.run("", "resume", plEnv); res.code != 0 {
		t.Fatalf("resume: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if !waitFor(15*time.Second, func() bool { return holds() == 2 }) {
		t.Errorf("the second hold was not logged; log %q", b.log())
	}
}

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
