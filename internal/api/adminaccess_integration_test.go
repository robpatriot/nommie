//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// adminCall is one call of the admin service, made as a person.
type adminCall struct {
	name string
	// make calls the service as the person, naming the user.
	make func(p *gamer, user int64) error
}

func adminCalls() []adminCall {
	return []adminCall{
		{
			"SearchUsers",
			func(p *gamer, _ int64) error { _, err := p.adminSearch("", 10, ""); return err },
		},
		{
			"GrantAdmin",
			func(p *gamer, user int64) error { _, err := p.adminGrant(user); return err },
		},
		{
			"RevokeAdmin",
			func(p *gamer, user int64) error { _, err := p.adminRevoke(user); return err },
		},
		{
			"ListAuditLog",
			func(p *gamer, _ int64) error { _, err := p.adminAudit(10, ""); return err },
		},
		{
			"GetDeployReport",
			func(p *gamer, _ int64) error { _, err := p.deployReport(); return err },
		},
	}
}

// A signed-in user who is not an admin is refused every call, and nothing
// changes.
func TestAnOrdinaryUserIsRefusedEveryAdminCall(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	pia := g.person("Pia")
	cal := g.person("Cal")
	// An admin made by a grant, so that the log is not empty and a wrongly
	// recorded refusal would add to it.
	if _, err := root.adminGrant(cal.id); err != nil {
		t.Fatal(err)
	}
	if _, err := root.adminRevoke(cal.id); err != nil {
		t.Fatal(err)
	}
	before := root.adminAuditAll()

	for _, c := range adminCalls() {
		// A user to grant, one to revoke, and the caller's own id.
		for _, target := range []int64{pia.id, cal.id, root.id} {
			refused(t, c.make(pia, target), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN))
		}
	}

	if pia.adminMe().GetAdmin() || cal.adminMe().GetAdmin() {
		t.Error("a refused call changed who is an admin")
	}
	if !root.adminMe().GetAdmin() {
		t.Error("a refused revoke made the admin an ordinary user")
	}
	after := root.adminAuditAll()
	if len(after) != len(before) {
		t.Errorf("the audit log holds %d entries after refused calls, want %d", len(after), len(before))
	}
}
