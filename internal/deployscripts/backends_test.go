package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
)

// The number of backends a public environment runs is stored with its values as
// SITE_BACKENDS. BACKEND_REPLICAS is what the main stack is given.

const backendsName = "SITE_BACKENDS"

func withBackends(example, value string) string {
	return withLine(example, backendsName, backendsName+"="+value)
}

// A public deploy gives the main stack the stored number, not the one in its
// environment, and logs that it ignores that one.
func TestDeployTakesTheStoredNumberOfBackends(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "check")
	st.eng.addConfig(valuesConfig("check"), withBackends(st.example(), "2"))
	res := st.deployRun("check", "BACKEND_REPLICAS=1")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if got := st.eng.stackReplicas("nommie-check"); !slices.Equal(got, []string{"2"}) {
		t.Errorf("the main stack was deployed with %q backends; want the stored 2", got)
	}
	if !slices.ContainsFunc(strings.Split(res.stderr, "\n"), func(line string) bool {
		return strings.Contains(line, "BACKEND_REPLICAS is ignored") && strings.Contains(line, backendsName)
	}) {
		t.Errorf("stderr %q does not say that BACKEND_REPLICAS is ignored for %s", res.stderr, backendsName)
	}
}

// values set and a deploy each refuse a number that is not a whole one above 0.
func TestABadNumberOfBackendsIsRefused(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"0", "two"} {
		t.Run("values set "+bad, func(t *testing.T) {
			t.Parallel()
			st := newStage(t)
			res := st.set("check", withBackends(st.example(), bad))
			if res.code != 1 || !strings.Contains(res.stderr, backendsName) {
				t.Errorf("exit %d, stderr %q; want 1 naming %s", res.code, res.stderr, backendsName)
			}
			if _, held := st.eng.config(valuesConfig("check")); held {
				t.Error("something was stored")
			}
		})
		t.Run("deploy "+bad, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), withBackends(st.example(), bad))
			res := st.deployRun("check")
			if res.code == 0 || !strings.Contains(res.stderr, backendsName) {
				t.Errorf("exit %d, stderr %q; want a refusal naming %s", res.code, res.stderr, backendsName)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
		})
	}
}

// status compares the stored number with the one the backend service wants.
func TestStatusComparesTheNumberOfBackends(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		wanted int
		fail   string
		row    string
	}{
		{"the same", 2, "", "2"},
		{"different", 1, "", "1 -> 2"},
		{"the backend cannot be inspected", 2, "service:inspect", "unknown -> 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newStatusStage(t)
			p.storeValues(withBackends(p.example(), "2"))
			p.eng.setService(plBackend, service{Image: p.prefix + "nommie-backend:run0", Replicas: c.wanted, Running: c.wanted})
			if c.fail != "" {
				p.eng.set("DOCKER_FAIL", c.fail)
			}
			if _, v := rows(t, p.status()); v[backendsName] != c.row {
				t.Errorf("%s %q; want %q", backendsName, v[backendsName], c.row)
			}
		})
	}
}

// A stack file that read the stored number itself could not be given 0 on a
// first deploy.
func TestCheckEnvironmentsFailsWhenAStackNamesTheNumberOfBackends(t *testing.T) {
	t.Parallel()
	readFiles(t, repoRoot(t), "scripts/check-environments", "deploy/postgres.yaml", "deploy/stack.yaml", "deploy/stack.public.yaml", "deploy/stack.local.yaml", "deploy/public.env.example")
	out, err := runCheckEnvironmentsOnCopy(t, "stack.public.yaml", func(body string) string {
		return body + "\n# " + backendsName + "\n"
	})
	if err == nil {
		t.Fatalf("check-environments passed with stack.public.yaml naming %s\n%s", backendsName, out)
	}
	wantExitOne(t, out, err)
	if !strings.Contains(out, "stack.public.yaml names "+backendsName) {
		t.Errorf("output %q does not name stack.public.yaml and %s", out, backendsName)
	}
}
