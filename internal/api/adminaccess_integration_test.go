//go:build integration

package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/robpatriot/nommie/internal/api"
	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// adminCall is one call of the admin service, made as a person.
type adminCall struct {
	name string
	// make calls the service as the person, naming the user.
	make func(p *gamer, user int64) error
	// bare calls the service with no session.
	bare func(g *gameEnv) error
}

func adminCalls() []adminCall {
	ctx := context.Background
	return []adminCall{
		{
			"SearchUsers",
			func(p *gamer, _ int64) error { _, err := p.adminSearch("", 10, ""); return err },
			func(g *gameEnv) error {
				_, err := g.adminClient().SearchUsers(ctx(), connect.NewRequest(&nommiev1.SearchUsersRequest{PageSize: 10}))
				return err
			},
		},
		{
			"GrantAdmin",
			func(p *gamer, user int64) error { _, err := p.adminGrant(user); return err },
			func(g *gameEnv) error {
				_, err := g.adminClient().GrantAdmin(ctx(), connect.NewRequest(&nommiev1.GrantAdminRequest{UserId: 1}))
				return err
			},
		},
		{
			"RevokeAdmin",
			func(p *gamer, user int64) error { _, err := p.adminRevoke(user); return err },
			func(g *gameEnv) error {
				_, err := g.adminClient().RevokeAdmin(ctx(), connect.NewRequest(&nommiev1.RevokeAdminRequest{UserId: 1}))
				return err
			},
		},
		{
			"ListAuditLog",
			func(p *gamer, _ int64) error { _, err := p.adminAudit(10, ""); return err },
			func(g *gameEnv) error {
				_, err := g.adminClient().ListAuditLog(ctx(), connect.NewRequest(&nommiev1.ListAuditLogRequest{PageSize: 10}))
				return err
			},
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

// A call with no session, or a session the server does not know, is refused as
// unauthenticated.
func TestAdminCallsWithNoSessionAreUnauthenticated(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	g.newAdmin("Root")
	for _, c := range adminCalls() {
		refused(t, c.bare(g), wantUnauthenticated)
	}
	stale := &gamer{g: g, id: 1, name: "stale", token: "not-a-session"}
	for _, c := range adminCalls() {
		refused(t, c.make(stale, 1), wantUnauthenticated)
	}
}

// Each admin call counts against the rate limit as every other call does.
func TestAdminCallsAreRateLimited(t *testing.T) {
	t.Parallel()
	for _, c := range adminCalls() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g := newGameEnvLimited(t, api.Limits{
				Calls:             ratelimit.Limit{Burst: 1, Every: time.Hour},
				SignIn:            gameLimit,
				StreamsPerUser:    manyStreams,
				StreamsPerAddress: manyStreams,
			})
			root := g.newAdmin("Root")
			// The one call the limit allows.
			if _, err := root.adminSearch("", 5, ""); err != nil {
				t.Fatalf("the first call: %v", err)
			}
			err := c.make(root, root.id+1)
			refusedWith(t, err, connect.CodeResourceExhausted, nommiev1.ErrorCode_ERROR_CODE_RATE_LIMITED)
		})
	}
}
