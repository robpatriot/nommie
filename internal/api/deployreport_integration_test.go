//go:build integration

package api_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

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

// A caller who is not an admin is refused, whether or not a report is stored.
func TestGetDeployReportRefusesWhoIsNotAnAdmin(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	ann := g.person("Ann")

	_, err := ann.deployReport()
	if code := refusedAny(t, err); code != nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN {
		t.Errorf("with no report stored, code = %v, want NOT_ADMIN", code)
	}

	g.storeDeployReport("manual", 0, "abc123", "none", "environment: local\n", time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	_, err = ann.deployReport()
	if code := refusedAny(t, err); code != nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN {
		t.Errorf("with a report stored, code = %v, want NOT_ADMIN", code)
	}
}

// With no row stored, report is unset.
func TestGetDeployReportWithNoRowHasNoReport(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")

	res, err := root.deployReport()
	if err != nil {
		t.Fatal(err)
	}
	if res.Report != nil {
		t.Errorf("report = %v, want unset", res.Report)
	}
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

// Each deploy replaces the row, so the call answers with the latest, and each
// kind of starter is given as its own value.
func TestGetDeployReportGivesTheLatestRowAndEachStarter(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	at := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	for _, c := range []struct {
		startedBy string
		want      nommiev1.DeployStarter
		exit      int
	}{
		{"automatic", nommiev1.DeployStarter_DEPLOY_STARTER_AUTOMATIC, 130},
		{"manual", nommiev1.DeployStarter_DEPLOY_STARTER_MANUAL, 0},
	} {
		at = at.Add(time.Hour)
		g.storeDeployReport(c.startedBy, c.exit, "tag-"+c.startedBy, "none", "environment: x\n", at)
		res, err := root.deployReport()
		if err != nil {
			t.Fatal(err)
		}
		r := res.GetReport()
		if r.GetStartedBy() != c.want || int(r.GetExitCode()) != c.exit || r.GetTag() != "tag-"+c.startedBy || r.GetVersion() != "none" {
			t.Errorf("after storing %s: report = %v", c.startedBy, r)
		}
		if !r.GetFinishedAt().AsTime().Equal(at) {
			t.Errorf("after storing %s: finished_at = %v, want %v", c.startedBy, r.GetFinishedAt().AsTime(), at)
		}
	}
}

// Any lines of names without ": " and values of any text, written as "name:
// value", come back as the same entries in the same order.
func TestGetDeployReportStatusSplitsAtTheFirstColonSpace(t *testing.T) {
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	// A name has no ": " and no line break; a value has no line break.
	entry := rapid.Custom(func(t *rapid.T) [2]string {
		name := rapid.StringMatching(`[a-zA-Z0-9_:./-]{1,12}`).Draw(t, "name")
		return [2]string{name, rapid.StringMatching(`[ -~]{0,20}`).Draw(t, "value")}
	})
	rapid.Check(t, func(t *rapid.T) {
		entries := rapid.SliceOfN(entry, 0, 8).Draw(t, "entries")
		blanks := rapid.SliceOfN(rapid.IntRange(0, 2), len(entries), len(entries)).Draw(t, "blank lines")
		var b strings.Builder
		for i, e := range entries {
			b.WriteString(strings.Repeat("\n", blanks[i]))
			b.WriteString(e[0] + ": " + e[1] + "\n")
		}
		g.storeDeployReport("manual", 0, "t", "none", b.String(), at)

		res, err := root.deployReport()
		if err != nil {
			t.Fatal(err)
		}
		got := statusEntries(res.GetReport())
		if len(got) == 0 && len(entries) == 0 {
			return
		}
		if !slices.Equal(got, entries) {
			t.Fatalf("status %q gave entries %q, want %q", b.String(), got, entries)
		}
	})
}
