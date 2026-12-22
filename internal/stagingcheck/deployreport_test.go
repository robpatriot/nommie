//go:build staging

package stagingcheck

import (
	"encoding/json"
	"strings"
	"testing"
)

// storedReport is a row of deploy_report as the deploy wrote it.
type storedReport struct {
	StartedBy string `json:"started_by"`
	ExitCode  int    `json:"exit_code"`
	Tag       string `json:"tag"`
	Version   string `json:"version"`
	Status    string `json:"status"`
}

// readDeployReports reads every row of deploy_report with psql in the running
// Postgres container, as the role and database the deploy writes it with.
func readDeployReports(t *testing.T) []storedReport {
	t.Helper()
	id := runningContainer(t, postgresService)
	out := mustDocker(t, "exec", id, "psql", "-X", "-q", "-At", "-U", "nommie_app", "-d", "nommie",
		"-c", "SELECT row_to_json(r) FROM deploy_report r")
	var rows []storedReport
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var row storedReport
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("decoding a deploy_report row %q: %v", line, err)
		}
		rows = append(rows, row)
	}
	return rows
}
