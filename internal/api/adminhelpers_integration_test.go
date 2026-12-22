//go:build integration

package api_test

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

// newAdmin signs in a person and makes them an admin, with no audit entry.
func (g *gameEnv) newAdmin(name string) *gamer {
	g.t.Helper()
	p := g.person(name)
	p.makeAdmin()
	return p
}

// personWithEmail signs in a person and returns the email they signed in
// with, which the test support gives each person in turn.
func (g *gameEnv) personWithEmail(name string) (*gamer, string) {
	g.t.Helper()
	p := g.person(name)
	return p, fmt.Sprintf("person%d@example.test", g.people)
}

// personWithLongEmail signs in a person with an email of the given length,
// which holds "long-email" and the person's number, and returns the email.
// A page of such people makes an answer as large as a test needs.
func (g *gameEnv) personWithLongEmail(name string, length int) (*gamer, string) {
	g.t.Helper()
	g.people++
	n := strconv.Itoa(g.people)
	local := "long-email-" + n + "-"
	const domain = "@example.test"
	if pad := length - len(local) - len(domain); pad > 0 {
		local += strings.Repeat("x", pad)
	}
	email := local + domain
	token, user := g.acc.signIn("sub-"+n, email, name)
	return &gamer{g: g, id: int64(user.ID), name: name, token: token}, email
}

func (p *gamer) adminSearch(query string, size int32, token string) (*nommiev1.SearchUsersResponse, error) {
	return gcall(p, p.g.adminClient().SearchUsers, &nommiev1.SearchUsersRequest{Query: query, PageSize: size, PageToken: token})
}

func (p *gamer) adminGrant(id int64) (*nommiev1.AdminUser, error) {
	res, err := gcall(p, p.g.adminClient().GrantAdmin, &nommiev1.GrantAdminRequest{UserId: id})
	if err != nil {
		return nil, err
	}
	return res.GetUser(), nil
}

func (p *gamer) adminRevoke(id int64) (*nommiev1.AdminUser, error) {
	res, err := gcall(p, p.g.adminClient().RevokeAdmin, &nommiev1.RevokeAdminRequest{UserId: id})
	if err != nil {
		return nil, err
	}
	return res.GetUser(), nil
}

func (p *gamer) adminAudit(size int32, token string) (*nommiev1.ListAuditLogResponse, error) {
	return gcall(p, p.g.adminClient().ListAuditLog, &nommiev1.ListAuditLogRequest{PageSize: size, PageToken: token})
}

// adminSearchAll follows the page tokens of a search of the query, at the
// page size, and returns each page's users.
func (p *gamer) adminSearchAll(query string, size int32) [][]*nommiev1.AdminUser {
	p.g.t.Helper()
	var pages [][]*nommiev1.AdminUser
	token := ""
	for {
		res, err := p.adminSearch(query, size, token)
		if err != nil {
			p.g.t.Fatalf("%s: searching %q: %v", p.name, query, err)
		}
		pages = append(pages, res.GetUsers())
		token = res.GetNextPageToken()
		if token == "" {
			return pages
		}
		if len(pages) > 1000 {
			p.g.t.Fatalf("a search does not end")
		}
	}
}

// adminSearchIDs returns the ids of every user matching the query, in the
// order the pages give them.
func (p *gamer) adminSearchIDs(query string) []int64 {
	p.g.t.Helper()
	var ids []int64
	for _, page := range p.adminSearchAll(query, 50) {
		for _, u := range page {
			ids = append(ids, u.GetUser().GetId())
		}
	}
	return ids
}

// adminAuditAll returns every entry of the audit log, newest first.
func (p *gamer) adminAuditAll() []*nommiev1.AuditEntry {
	p.g.t.Helper()
	var entries []*nommiev1.AuditEntry
	token := ""
	for {
		res, err := p.adminAudit(50, token)
		if err != nil {
			p.g.t.Fatalf("%s: reading the audit log: %v", p.name, err)
		}
		entries = append(entries, res.GetEntries()...)
		token = res.GetNextPageToken()
		if token == "" {
			return entries
		}
	}
}

// requireAuditCount requires the audit log to hold n entries.
func (p *gamer) requireAuditCount(n int) {
	p.g.t.Helper()
	if got := len(p.adminAuditAll()); got != n {
		p.g.t.Errorf("the audit log holds %d entries, want %d", got, n)
	}
}

// adminMe returns the person as GetMe shows them.
func (p *gamer) adminMe() *nommiev1.User {
	p.g.t.Helper()
	c := nommiev1connect.NewUserServiceClient(http.DefaultClient, p.g.base, compatible())
	return gok(p, c.GetMe, &nommiev1.GetMeRequest{}).GetUser()
}

// adminIDsInDatabase reads the ids of the admins from the table, for a test
// that must know who may make a call.
func (g *gameEnv) adminIDsInDatabase() []int64 {
	g.t.Helper()
	rows, err := g.acc.pool.Query(g.t.Context(), "SELECT id FROM users WHERE is_admin ORDER BY id")
	if err != nil {
		g.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		g.t.Fatal(err)
	}
	return ids
}

// abandonedTable starts a game of four people and has each leave it in turn,
// which leaves it abandoned.
func (g *gameEnv) abandonedTable(names ...string) *gameTable {
	g.t.Helper()
	tb := g.startedTable(names...)
	for _, p := range tb.seats {
		gok(p, g.client.LeaveGame, &nommiev1.LeaveGameRequest{GameId: tb.id, Version: p.current(tb.id)})
	}
	if got := phaseOf(tb.seats[0].game(tb.id)); got != nommiev1.Phase_PHASE_ABANDONED {
		g.t.Fatalf("after every player left, the game is in phase %v, want abandoned", got)
	}
	return tb
}

// idsOf returns the ids of the users.
func idsOf(users []*nommiev1.AdminUser) []int64 {
	ids := make([]int64, len(users))
	for i, u := range users {
		ids[i] = u.GetUser().GetId()
	}
	return ids
}
