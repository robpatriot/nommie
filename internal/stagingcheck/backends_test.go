//go:build staging

package stagingcheck

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Criterion 19.
func TestTwoBackendsRun(t *testing.T) {
	requireTwoBackends(t)
}

// getMeLines counts, for each of the tasks, the request lines logged for
// GetMe. It reads no other task's log: Swarm may remove a stopped task's
// container at any time.
func getMeLines(t *testing.T, tasks []string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, task := range tasks {
		for _, l := range mustTaskLogs(t, taskLabel, task) {
			for line := range strings.Lines(l.text) {
				if strings.Contains(line, `"msg":"request"`) && strings.Contains(line, `"path":"/api/nommie.v1.UserService/GetMe"`) {
					counts[task]++
				}
			}
		}
	}
	return counts
}

// Criterion 20.
func TestCallsReachBothBackends(t *testing.T) {
	requireTwoBackends(t)
	out := mustDocker(t, "service", "ps", "--no-trunc", "--filter", "desired-state=running", "--format", "{{.ID}}", backendService)
	running := strings.Fields(out)
	if len(running) != 2 {
		t.Fatalf("running backend tasks = %v, want 2", running)
	}
	before := getMeLines(t, running)

	const calls = 20
	// One after another, each begun once the one before was answered: made at
	// once, the calls force several connections to the backends and pass
	// whatever Caddy does with them.
	for i := range calls {
		status, _, _, err := getMe(t.Context(), newClient(nil))
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if status != http.StatusUnauthorized {
			t.Fatalf("call %d status = %d, want 401", i, status)
		}
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		after := getMeLines(t, running)
		var missing []string
		for _, id := range running {
			if after[id] <= before[id] {
				missing = append(missing, id)
			}
		}
		if len(missing) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no new GetMe request line from tasks %v within ten seconds (before %v, after %v)", missing, before, after)
		}
		time.Sleep(time.Second)
	}
}
