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
