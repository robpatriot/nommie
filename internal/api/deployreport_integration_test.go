//go:build integration

package api_test

import (
	"slices"
	"testing"
	"time"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/testdb"
)

func (p *gamer) deployReport() (*nommiev1.GetDeployReportResponse, error) {
	return gcall(p, p.g.adminClient().GetDeployReport, &nommiev1.GetDeployReportRequest{})
}

// storeDeployReport writes the one row as a deploy does, as the schema's
// owner, replacing any row there.
func (g *gameEnv) storeDeployReport(startedBy string, exitCode int, tag, version, status string, finishedAt time.Time) {
	g.t.Helper()
	_, err := testdb.Owner(g.t, g.acc.pool).Exec(g.t.Context(), `
		INSERT INTO deploy_report (finished_at, started_by, exit_code, tag, version, status)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (only_row) DO UPDATE SET
			finished_at = EXCLUDED.finished_at, started_by = EXCLUDED.started_by,
			exit_code = EXCLUDED.exit_code, tag = EXCLUDED.tag,
			version = EXCLUDED.version, status = EXCLUDED.status`,
		finishedAt, startedBy, exitCode, tag, version, status)
	if err != nil {
		g.t.Fatalf("storing a deploy report: %v", err)
	}
}

func statusEntries(report *nommiev1.DeployReport) [][2]string {
	var out [][2]string
	for _, l := range report.GetStatus() {
		out = append(out, [2]string{l.GetName(), l.GetValue()})
	}
	return out
}

// A stored row is given with its time, starter, exit code, tag and version,
// and its status as one entry for each line that is not empty, in order.
func TestGetDeployReportGivesTheStoredRow(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")

	finished := time.Date(2026, 12, 21, 9, 30, 15, 0, time.UTC)
	status := "environment: local\n" +
		"\n" +
		"last deployed: 2026-12-21T09:30:00Z: by hand\n" +
		"held\n" +
		"empty value: \n" +
		"highest: unknown\n" +
		"\n"
	g.storeDeployReport("automatic", 3, "0123abc", "v1.2", status, finished)

	res, err := root.deployReport()
	if err != nil {
		t.Fatal(err)
	}
	r := res.GetReport()
	if r == nil {
		t.Fatal("report is unset, want the stored row")
	}
	if got := r.GetFinishedAt().AsTime(); !got.Equal(finished) {
		t.Errorf("finished_at = %v, want %v", got, finished)
	}
	if r.GetStartedBy() != nommiev1.DeployStarter_DEPLOY_STARTER_AUTOMATIC {
		t.Errorf("started_by = %v, want automatic", r.GetStartedBy())
	}
	if r.GetExitCode() != 3 {
		t.Errorf("exit_code = %d, want 3", r.GetExitCode())
	}
	if r.GetTag() != "0123abc" || r.GetVersion() != "v1.2" {
		t.Errorf("tag %q, version %q, want 0123abc and v1.2", r.GetTag(), r.GetVersion())
	}
	want := [][2]string{
		{"environment", "local"},
		{"last deployed", "2026-12-21T09:30:00Z: by hand"},
		{"held", ""},
		{"empty value", ""},
		{"highest", "unknown"},
	}
	if got := statusEntries(r); !slices.Equal(got, want) {
		t.Errorf("status entries = %q, want %q", got, want)
	}
}
