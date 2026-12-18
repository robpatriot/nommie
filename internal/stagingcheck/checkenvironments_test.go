//go:build staging

package stagingcheck

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Criterion 29: scripts/check-environments passes whatever DEPLOY_STARTED_BY
// the caller has, since the stacks are compared as they render with nothing
// said.
func TestCheckEnvironmentsPassesWhateverWhoStartedTheDeploy(t *testing.T) {
	for _, value := range []string{"", "automatic", "manual", "anything"} {
		t.Run("DEPLOY_STARTED_BY="+value, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(repoRoot(t), "scripts", "check-environments"))
			cmd.Dir = repoRoot(t)
			cmd.Env = cmd.Environ()
			if value != "" {
				cmd.Env = append(cmd.Env, "DEPLOY_STARTED_BY="+value)
			}
			cmd.WaitDelay = 5 * time.Second
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("check-environments: %v\n%s", err, out)
			}
		})
	}
}
