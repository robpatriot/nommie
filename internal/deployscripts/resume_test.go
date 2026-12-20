package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
)

// Criterion 26: resume sets the label of the backend service to automatic,
// by a change of the service alone, and releases its lock.
func TestResumeSetsTheLabel(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.addService("nommie-check_backend")
	st.eng.addService("nommie-other_backend")
	res := st.run("", "resume", "check")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got := st.eng.labels("nommie-check_backend"); !slices.Equal(got, []string{"nommie.started-by=automatic"}) {
		t.Errorf("the labels of the backend are %v; want nommie.started-by=automatic", got)
	}
	if got := st.eng.labels("nommie-other_backend"); len(got) != 0 {
		t.Errorf("another environment's backend got the labels %v", got)
	}
	updates := st.eng.calls("service update")
	if len(updates) != 1 || strings.Contains(updates[0], "--force") {
		t.Errorf("service updates %v; want one, with no --force", updates)
	}
	if calls := st.eng.calls("stack"); len(calls) != 0 {
		t.Errorf("resume ran %v; it replaces no task", calls)
	}
	st.wantNoLock(t, "check")
}

// Criterion 26: with no such stack it exits 1, and changes nothing.
func TestResumeWithNoStack(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.addService("nommie-other_backend")
	res := st.run("", "resume", "check")
	if res.code != 1 {
		t.Errorf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	if updates := st.eng.calls("service update"); len(updates) != 0 {
		t.Errorf("resume ran %v", updates)
	}
	st.wantNoLock(t, "check")
}

func TestResumeUsageErrors(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	st.eng.addService("nommie-check_backend")
	for _, args := range [][]string{nil, {"check", "extra"}} {
		if res := st.run("", "resume", args...); res.code != 2 {
			t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
		}
	}
	if updates := st.eng.calls("service update"); len(updates) != 0 {
		t.Errorf("a usage error ran %v", updates)
	}
}
