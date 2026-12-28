//go:build integration

package api_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"pgregory.net/rapid"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/testdb"
)

// storeDeployHold sets the three hold columns of the one row, as the schema's
// owner. All three nil clears the hold.
func (g *gameEnv) storeDeployHold(heldAt *time.Time, version, reason *string) {
	g.t.Helper()
	tag, err := testdb.Owner(g.t, g.acc.pool).Exec(g.t.Context(),
		"UPDATE deploy_report SET held_at = $1, held_version = $2, held_reason = $3",
		heldAt, version, reason)
	if err != nil {
		g.t.Fatalf("storing a hold: %v", err)
	}
	if tag.RowsAffected() != 1 {
		g.t.Fatalf("storing a hold changed %d rows, want 1", tag.RowsAffected())
	}
}

func (p *gamer) mustDeployReport(t *testing.T) *nommiev1.DeployReport {
	t.Helper()
	res, err := p.deployReport()
	if err != nil {
		t.Fatal(err)
	}
	if res.GetReport() == nil {
		t.Fatal("report is unset, want the stored row")
	}
	return res.GetReport()
}

func withoutHold(r *nommiev1.DeployReport) *nommiev1.DeployReport {
	c, _ := proto.Clone(r).(*nommiev1.DeployReport)
	c.Hold = nil
	return c
}

// hold is unset while the three columns are null, carries their time, version
// and reason once they are set, and is unset again once they are null, with the
// rest of the report the same throughout.
func TestGetDeployReportHoldFollowsTheThreeColumns(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	g.storeDeployReport("automatic", 1, "0123abc", "v1.2",
		"environment: production\nheld: no\n", time.Date(2026, 12, 21, 9, 30, 15, 0, time.UTC))

	before := root.mustDeployReport(t)
	if before.Hold != nil {
		t.Fatalf("with the columns null, hold = %v, want unset", before.Hold)
	}

	heldAt := time.Date(2026, 12, 23, 17, 4, 5, 123456000, time.UTC)
	version := "v1.3"
	reason := "SITE_BACKENDS is missing; the secret google_client_secret is missing"
	g.storeDeployHold(&heldAt, &version, &reason)

	held := root.mustDeployReport(t)
	hold := held.GetHold()
	if hold == nil {
		t.Fatal("with the columns set, hold is unset")
	}
	if hold.GetHeldAt() == nil || !hold.GetHeldAt().AsTime().Equal(heldAt) {
		t.Errorf("held_at = %v, want %v", hold.GetHeldAt().AsTime(), heldAt)
	}
	if hold.GetVersion() != version {
		t.Errorf("hold version = %q, want %q", hold.GetVersion(), version)
	}
	if hold.GetReason() != reason {
		t.Errorf("hold reason = %q, want %q", hold.GetReason(), reason)
	}
	if !proto.Equal(withoutHold(held), before) {
		t.Errorf("with a hold the other fields are %v, want %v", withoutHold(held), before)
	}

	g.storeDeployHold(nil, nil, nil)
	after := root.mustDeployReport(t)
	if after.Hold != nil {
		t.Errorf("with the columns null again, hold = %v, want unset", after.Hold)
	}
	if !proto.Equal(after, before) {
		t.Errorf("after the hold is cleared the report is %v, want %v", after, before)
	}
}

// Any time, version and reason the columns hold come back as stored.
func TestGetDeployReportGivesAnyHoldAsStored(t *testing.T) {
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	g.storeDeployReport("manual", 0, "t", "v1.0", "environment: staging\n", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	before := root.mustDeployReport(t)

	// Postgres text holds no NUL, and timestamptz is to the microsecond.
	text := rapid.StringMatching(`[^\x00]{1,60}`)
	rapid.Check(t, func(rt *rapid.T) {
		heldAt := time.UnixMicro(rapid.Int64Range(0, 4_000_000_000_000_000).Draw(rt, "held at")).UTC()
		version := text.Draw(rt, "version")
		reason := text.Draw(rt, "reason")
		g.storeDeployHold(&heldAt, &version, &reason)

		res, err := root.deployReport()
		if err != nil {
			rt.Fatal(err)
		}
		got := res.GetReport()
		hold := got.GetHold()
		if hold == nil {
			rt.Fatal("hold is unset")
		}
		if !hold.GetHeldAt().AsTime().Equal(heldAt) || hold.GetVersion() != version || hold.GetReason() != reason {
			rt.Fatalf("hold = %v %q %q, want %v %q %q",
				hold.GetHeldAt().AsTime(), hold.GetVersion(), hold.GetReason(), heldAt, version, reason)
		}
		if !proto.Equal(withoutHold(got), before) {
			rt.Fatalf("the other fields are %v, want %v", withoutHold(got), before)
		}
	})
}
