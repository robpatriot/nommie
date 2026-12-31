package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
)

// After a take-down, Postgres is started to read the schema record, and a
// refusal takes the stack down again. The stand-in does not keep a stack it is
// asked to deploy, so the test keeps the one the deploy makes beforehand, with
// no network.
func TestDeployRefusedAfterATakeDownLeavesNoStackUp(t *testing.T) {
	t.Parallel()
	const stack = "nommie-local"
	st := deployStage(t, "local")
	backend := st.imagesOf("local", deployTag)[0]
	st.eng.set("DOCKER_TIMES", backend+"=1700001000")
	st.eng.set("DOCKER_SCHEMA_RECORD", "storedtag 1700005000 1700002000 v2027.1.2 removal no")
	st.eng.set("DOCKER_NETWORK_UP", "none")
	st.eng.set("DOCKER_SERVICES", "kept")
	st.eng.setService(stack+"_postgres", service{Replicas: 1, Running: 1})
	st.eng.addStack(stack)
	res := st.deployRun("local")
	if res.code != 1 {
		t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	for _, want := range []string{"refused, and nothing changed", "storedtag", "v2027.1.2"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr %q; want it to hold %q", res.stderr, want)
		}
	}
	if deployed := st.stacksDeployed(); !slices.Equal(deployed, []string{stack}) {
		t.Errorf("stacks deployed %v; want the main stack alone, and no migration", deployed)
	}
	if got := st.eng.stackReplicas(stack); !slices.Equal(got, []string{"0"}) {
		t.Errorf("the main stack was deployed with %v backends; want 0", got)
	}
	if left := st.eng.stacks(); len(left) != 0 {
		t.Errorf("stacks left up %v; want none", left)
	}
	if calls := st.eng.calls("volume rm"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
	st.wantNoLock(t, "local")
}
