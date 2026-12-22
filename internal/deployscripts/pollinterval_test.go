package deployscripts_test

import (
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

const pollIntervalName = "SITE_POLL_INTERVAL"

var wholeNumber = regexp.MustCompile(`^[1-9][0-9]*$`)

// The example lists SITE_POLL_INTERVAL with a whole number above 0.
func TestExampleListsThePollInterval(t *testing.T) {
	t.Parallel()
	found := false
	for _, line := range strings.Split(readExample(t), "\n") {
		if value, ok := strings.CutPrefix(line, pollIntervalName+"="); ok {
			found = true
			if !wholeNumber.MatchString(value) {
				t.Errorf("the example gives %s as %q; want a whole number above 0", pollIntervalName, value)
			}
		}
	}
	if !found {
		t.Errorf("the example does not list %s", pollIntervalName)
	}
}

// A whole number of seconds above 0 is stored and shown back exactly.
func TestValuesSetAcceptsAPollInterval(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, number := range []string{"1", "60", "3600", "86400"} {
		t.Run(number, func(t *testing.T) {
			st := newStage(t)
			content := withLine(example, pollIntervalName, pollIntervalName+"="+number)
			if res := st.set("check", content); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if res := st.show("check"); res.stdout != content {
				t.Errorf("show printed %q; want %q", res.stdout, content)
			}
		})
	}
}

// Any other value is refused, naming the variable, and what was stored stays.
func TestValuesSetRefusesOtherPollIntervals(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, bad := range []string{"0", "00", "060", "-5", "1.5", "1m", "1h", " 60", "60 ", "x", "6 0", "1e3", ""} {
		t.Run("["+bad+"]", func(t *testing.T) {
			for _, previous := range []string{"", example} {
				st := newStage(t)
				if previous != "" {
					st.eng.addConfig(valuesConfig("check"), previous)
				}
				res := st.set("check", withLine(example, pollIntervalName, pollIntervalName+"="+bad))
				if res.code != 1 {
					t.Errorf("%q: exit %d, stderr %q; want 1", bad, res.code, res.stderr)
				}
				if !strings.Contains(res.stderr, pollIntervalName) {
					t.Errorf("stderr %q does not name %s", res.stderr, pollIntervalName)
				}
				stored, held := st.eng.config(valuesConfig("check"))
				if held != (previous != "") || stored != previous {
					t.Errorf("after the refusal the stored values are %q (held %v); want %q", stored, held, previous)
				}
			}
		})
	}
}

// A file without SITE_POLL_INTERVAL is refused.
func TestValuesSetRefusesAMissingPollInterval(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	var kept []string
	for _, line := range strings.Split(example, "\n") {
		if !strings.HasPrefix(line, pollIntervalName+"=") {
			kept = append(kept, line)
		}
	}
	st := newStage(t)
	res := st.set("check", strings.Join(kept, "\n"))
	if res.code != 1 || !strings.Contains(res.stderr, pollIntervalName) {
		t.Errorf("exit %d, stderr %q; want 1 naming %s", res.code, res.stderr, pollIntervalName)
	}
	if _, held := st.eng.config(valuesConfig("check")); held {
		t.Error("something was stored")
	}
}

// As a property: whatever is not a whole number above 0 is refused.
func TestValuesSetRefusesAnythingButAWholeNumber(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[0-9a-z. +-]{1,8}`).Filter(func(s string) bool {
			return !wholeNumber.MatchString(s)
		}).Draw(rt, "value")
		st.eng.fresh()
		res := st.set("check", withLine(example, pollIntervalName, pollIntervalName+"="+value))
		if res.code != 1 {
			rt.Fatalf("%q: exit %d, stderr %q; want 1", value, res.code, res.stderr)
		}
		if !strings.Contains(res.stderr, pollIntervalName) {
			rt.Fatalf("%q: stderr %q does not name the variable", value, res.stderr)
		}
		if _, held := st.eng.config(valuesConfig("check")); held {
			rt.Fatalf("%q: something was stored", value)
		}
	})
}

// As a property: a whole number above 0 is stored and shown back.
func TestValuesSetStoresAnyWholeNumber(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	st := newStage(t)
	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[1-9][0-9]{0,8}`).Draw(rt, "value")
		st.eng.fresh()
		content := withLine(example, pollIntervalName, pollIntervalName+"="+value)
		if res := st.set("check", content); res.code != 0 {
			rt.Fatalf("%q: exit %d, stderr %q; want 0", value, res.code, res.stderr)
		}
		if res := st.show("check"); res.stdout != content {
			rt.Fatalf("show printed %q; want %q", res.stdout, content)
		}
	})
}

// A deploy refuses a stored value that is not a whole number above 0, naming
// it, before any docker stack command; a good one reaches the rendering.
func TestDeployRefusesOtherStoredPollIntervals(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for _, bad := range []string{"0", "00", "060", "-5", "1.5", "1m", " 60", "x", "6 0", ""} {
		t.Run("["+bad+"]", func(t *testing.T) {
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), withLine(example, pollIntervalName, pollIntervalName+"="+bad))
			st.eng.set("DOCKER_FAIL", "stack:config")
			res := st.deployRun("check")
			if res.code == 0 {
				t.Fatalf("exit 0; stderr %q", res.stderr)
			}
			if !strings.Contains(res.stderr, pollIntervalName) {
				t.Errorf("stderr %q does not name %s", res.stderr, pollIntervalName)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			st.wantNoLock(t, "check")
		})
	}
	for _, good := range []string{"1", "60", "86400"} {
		t.Run(good+" is taken", func(t *testing.T) {
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), withLine(example, pollIntervalName, pollIntervalName+"="+good))
			st.eng.set("DOCKER_FAIL", "stack:config")
			res := st.deployRun("check")
			if len(st.eng.calls("stack config")) == 0 {
				t.Errorf("the deploy did not get as far as rendering the stack: exit %d, stderr %q", res.code, res.stderr)
			}
		})
	}
}
