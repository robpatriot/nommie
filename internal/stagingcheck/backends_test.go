//go:build staging

package stagingcheck

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Criterion 19.
func TestTwoBackendsRun(t *testing.T) {
	requireTwoBackends(t)
}

// getMeLines counts, for each task id (its first twelve characters, as the
// labelled log shows them), the request lines logged for GetMe.
func getMeLines(logs string) map[string]int {
	counts := map[string]int{}
	for _, line := range strings.Split(logs, "\n") {
		label, rest, ok := strings.Cut(line, " ")
		if !ok || !strings.Contains(rest, `"msg":"request"`) || !strings.Contains(rest, `"path":"/api/nommie.v1.UserService/GetMe"`) {
			continue
		}
		label, _, _ = strings.Cut(label, "@")
		parts := strings.Split(label, ".")
		counts[parts[len(parts)-1]]++
	}
	return counts
}

// Criterion 20.
func TestCallsReachBothBackends(t *testing.T) {
	requireTwoBackends(t)
	out := mustDocker(t, "service", "ps", "--filter", "desired-state=running", "--format", "{{.ID}}", backendService)
	running := strings.Fields(out)
	if len(running) != 2 {
		t.Fatalf("running backend tasks = %v, want 2", running)
	}
	before := getMeLines(serviceLogs(backendService, false))

	const calls = 20
	var wg sync.WaitGroup
	start := make(chan struct{})
	statuses := make([]int, calls)
	errs := make([]error, calls)
	for i := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses[i], _, _, errs[i] = getMe(t.Context(), newClient(nil))
		}()
	}
	close(start)
	wg.Wait()
	for i := range calls {
		if errs[i] != nil {
			t.Fatalf("call %d: %v", i, errs[i])
		}
		if statuses[i] != http.StatusUnauthorized {
			t.Fatalf("call %d status = %d, want 401", i, statuses[i])
		}
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		after := getMeLines(serviceLogs(backendService, false))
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
