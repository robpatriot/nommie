package deployscripts_test

import (
	"strings"
	"testing"
)

// The number of backends a public environment runs is stored with its values as
// SITE_BACKENDS. BACKEND_REPLICAS is what the main stack is given.

const backendsName = "SITE_BACKENDS"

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
