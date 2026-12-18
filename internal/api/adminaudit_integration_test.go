//go:build integration

package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
	"github.com/robpatriot/nommie/internal/gen/nommie/v1/nommiev1connect"
)

// op is one change an admin makes to who is an admin.
type op struct {
	grant  bool
	target *gamer
}

func (o op) action() nommiev1.AuditAction {
	if o.grant {
		return nommiev1.AuditAction_AUDIT_ACTION_GRANT_ADMIN
	}
	return nommiev1.AuditAction_AUDIT_ACTION_REVOKE_ADMIN
}

// apply makes the change as the person and requires it to succeed.
func (o op) apply(t *testing.T, by *gamer) {
	t.Helper()
	var err error
	if o.grant {
		_, err = by.adminGrant(o.target.id)
	} else {
		_, err = by.adminRevoke(o.target.id)
	}
	if err != nil {
		t.Fatalf("%s: %+v: %v", by.name, o, err)
	}
}

// The log lists the entries newest first, in pages that follow their tokens.
func TestTheAuditLogIsNewestFirstInPages(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	ann, bo := g.person("Ann"), g.person("Bo")
	made := []op{{true, ann}, {true, bo}, {false, ann}, {false, bo}, {true, ann}}
	for _, o := range made {
		o.apply(t, root)
	}

	all := root.adminAuditAll()
	if len(all) != len(made) {
		t.Fatalf("the log holds %d entries, want %d", len(all), len(made))
	}
	for i, e := range all {
		o := made[len(made)-1-i]
		if e.GetAction() != o.action() || e.GetTarget().GetId() != o.target.id {
			t.Errorf("entry %d is %v of %d, want the change made %dth from last: %v of %d",
				i, e.GetAction(), e.GetTarget().GetId(), i+1, o.action(), o.target.id)
		}
		if i > 0 && e.GetId() >= all[i-1].GetId() {
			t.Errorf("entry %d has id %d after id %d", i, e.GetId(), all[i-1].GetId())
		}
	}

	// Pages of 2, 2 and 1.
	var sizes []int
	var ids []int64
	token := ""
	for {
		res, err := root.adminAudit(2, token)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(res.GetEntries()))
		for _, e := range res.GetEntries() {
			ids = append(ids, e.GetId())
		}
		token = res.GetNextPageToken()
		if token == "" {
			break
		}
		if len(sizes) > 10 {
			t.Fatal("the pages do not end")
		}
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) {
		t.Errorf("pages of %v, want [2 2 1]", sizes)
	}
	var want []int64
	for _, e := range all {
		want = append(want, e.GetId())
	}
	if !slices.Equal(ids, want) {
		t.Errorf("the pages hold ids %v, want %v", ids, want)
	}

	// Exactly a page's worth has no token; one more has.
	if res, err := root.adminAudit(5, ""); err != nil || res.GetNextPageToken() != "" || len(res.GetEntries()) != 5 {
		t.Errorf("a page of five of five entries: %d entries, token %q, err %v", len(res.GetEntries()), res.GetNextPageToken(), err)
	}
	if res, err := root.adminAudit(4, ""); err != nil || res.GetNextPageToken() == "" || len(res.GetEntries()) != 4 {
		t.Errorf("a page of four of five entries: %d entries, token %q, err %v", len(res.GetEntries()), res.GetNextPageToken(), err)
	}

	// An entry made between two pages neither repeats nor removes one.
	first, err := root.adminAudit(2, "")
	if err != nil {
		t.Fatal(err)
	}
	op{false, bo}.apply(t, root)
	rest, err := root.adminAudit(50, first.GetNextPageToken())
	if err != nil {
		t.Fatal(err)
	}
	var seen []int64
	for _, e := range slices.Concat(first.GetEntries(), rest.GetEntries()) {
		seen = append(seen, e.GetId())
	}
	if !slices.Equal(seen, want) {
		t.Errorf("the pages hold ids %v, want %v", seen, want)
	}
}

// A grant or revoke that changed the flag adds one entry with the action, the
// actor, the target and the instant.
func TestAGrantAndARevokeAreEachRecorded(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	ann := g.person("Ann")

	for _, o := range []op{{true, ann}, {false, ann}} {
		before := len(root.adminAuditAll())
		from := time.Now().Add(-time.Minute)
		o.apply(t, root)
		to := time.Now().Add(time.Minute)
		entries := root.adminAuditAll()
		if len(entries) != before+1 {
			t.Fatalf("a change added %d entries, want one", len(entries)-before)
		}
		e := entries[0]
		if e.GetAction() != o.action() {
			t.Errorf("the action is %v, want %v", e.GetAction(), o.action())
		}
		if e.GetActor().GetId() != root.id || e.GetTarget().GetId() != ann.id {
			t.Errorf("the entry has actor %v and target %v, want Root and Ann", e.GetActor(), e.GetTarget())
		}
		if at := e.GetAt().AsTime(); e.GetAt() == nil || at.Before(from) || at.After(to) {
			t.Errorf("the entry is at %v, want between %v and %v", e.GetAt(), from, to)
		}
		if e.GetGameId() != 0 || e.GetGameName() != "" || e.GetGamePhase() != nommiev1.Phase_PHASE_UNSPECIFIED {
			t.Errorf("the entry holds game fields: %v", e)
		}
	}
}

// Actor and target are given as they are now, and an entry holds no email.
func TestAuditEntriesShowTheUsersAsTheyAreNow(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	ann := g.person("Ann")
	bo := g.newAdmin("Bo")
	cy := g.person("Cy")

	op{true, ann}.apply(t, root)
	gok(ann, nommiev1connect.NewUserServiceClient(http.DefaultClient, g.base, compatible()).SetDisplayName, &nommiev1.SetDisplayNameRequest{DisplayName: "Annie"})
	op{true, cy}.apply(t, bo)
	op{false, bo}.apply(t, root)
	op{false, ann}.apply(t, root)

	res, err := root.adminAudit(50, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.String(), "@") || strings.Contains(res.String(), "example.test") {
		t.Errorf("the log holds an email: %v", res)
	}
	byAction := func(a nommiev1.AuditAction, target int64) *nommiev1.AuditEntry {
		for _, e := range res.GetEntries() {
			if e.GetAction() == a && e.GetTarget().GetId() == target {
				return e
			}
		}
		t.Fatalf("no %v entry of user %d in %v", a, target, res)
		return nil
	}
	grantedAnn := byAction(nommiev1.AuditAction_AUDIT_ACTION_GRANT_ADMIN, ann.id)
	// Ann is now called Annie and is no longer an admin.
	if tg := grantedAnn.GetTarget(); tg.GetDisplayName() != "Annie" || tg.GetAdmin() {
		t.Errorf("the target of Ann's grant is %v, want Annie, not an admin", tg)
	}
	if a := grantedAnn.GetActor(); a.GetId() != root.id || a.GetDisplayName() != "Root" || !a.GetAdmin() {
		t.Errorf("the actor of Ann's grant is %v, want Root, an admin", a)
	}
	grantedCy := byAction(nommiev1.AuditAction_AUDIT_ACTION_GRANT_ADMIN, cy.id)
	// Bo, who granted it, has since been revoked.
	if a := grantedCy.GetActor(); a.GetId() != bo.id || a.GetAdmin() {
		t.Errorf("the actor of Cy's grant is %v, want Bo, no longer an admin", a)
	}
	if tg := grantedCy.GetTarget(); tg.GetDisplayName() != "Cy" || !tg.GetAdmin() {
		t.Errorf("the target of Cy's grant is %v, want Cy, an admin", tg)
	}
}
