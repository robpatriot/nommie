//go:build integration

package api_test

import (
	"slices"
	"strconv"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"pgregory.net/rapid"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// A grant makes an ordinary user an admin, and answers with the user as a
// search shows them.
func TestAGrantMakesAnOrdinaryUserAnAdmin(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	ann, email := g.personWithEmail("Ann Grantee")

	if ann.adminMe().GetAdmin() {
		t.Fatal("an ordinary user is shown as an admin")
	}
	answer, err := root.adminGrant(ann.id)
	if err != nil {
		t.Fatalf("the grant: %v", err)
	}
	if answer.GetUser().GetId() != ann.id || !answer.GetUser().GetAdmin() ||
		answer.GetUser().GetDisplayName() != "Ann Grantee" || answer.GetEmail() != email {
		t.Errorf("the grant answered %v, want Ann as an admin with email %q", answer, email)
	}
	found := root.adminSearchAll("ann grantee", 10)
	if len(found) != 1 || len(found[0]) != 1 || !proto.Equal(found[0][0], answer) {
		t.Errorf("a search shows %v, the grant answered %v", found, answer)
	}
	if !ann.adminMe().GetAdmin() {
		t.Error("GetMe does not say the user is an admin")
	}
	if _, err := ann.adminSearch("", 5, ""); err != nil {
		t.Errorf("the new admin's search: %v", err)
	}
}

// A grant to an admin succeeds with the same answer and adds no entry.
func TestAGrantToAnAdminChangesNothing(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	ann := g.person("Ann")
	bo := g.newAdmin("Bo")

	first, err := root.adminGrant(ann.id)
	if err != nil {
		t.Fatal(err)
	}
	root.requireAuditCount(1)
	again, err := root.adminGrant(ann.id)
	if err != nil {
		t.Fatalf("granting to an admin: %v", err)
	}
	if !proto.Equal(first, again) {
		t.Errorf("the second grant answered %v, the first %v", again, first)
	}
	root.requireAuditCount(1)

	// An admin the grant never made.
	made, err := root.adminGrant(bo.id)
	if err != nil {
		t.Fatal(err)
	}
	if !made.GetUser().GetAdmin() || made.GetUser().GetId() != bo.id {
		t.Errorf("granting to Bo answered %v", made)
	}
	root.requireAuditCount(1)
}

// A revoke makes another admin an ordinary user, who is then refused the
// admin calls.
func TestARevokeMakesAnAdminAnOrdinaryUser(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	bo, email := g.personWithEmail("Bo")
	bo.makeAdmin()

	if _, err := bo.adminSearch("", 5, ""); err != nil {
		t.Fatalf("an admin's search: %v", err)
	}
	answer, err := root.adminRevoke(bo.id)
	if err != nil {
		t.Fatalf("the revoke: %v", err)
	}
	if answer.GetUser().GetId() != bo.id || answer.GetUser().GetAdmin() ||
		answer.GetUser().GetDisplayName() != "Bo" || answer.GetEmail() != email {
		t.Errorf("the revoke answered %v, want Bo as an ordinary user", answer)
	}
	for _, c := range adminCalls() {
		refused(t, c.make(bo, root.id), wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN))
	}
	if bo.adminMe().GetAdmin() {
		t.Error("GetMe still says the user is an admin")
	}
	root.requireAuditCount(1)
}

// A revoke from an ordinary user succeeds with the same answer and adds no
// entry.
func TestARevokeFromAnOrdinaryUserChangesNothing(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	pia := g.person("Pia")
	bo := g.newAdmin("Bo")

	first, err := root.adminRevoke(bo.id)
	if err != nil {
		t.Fatal(err)
	}
	root.requireAuditCount(1)
	again, err := root.adminRevoke(bo.id)
	if err != nil {
		t.Fatalf("revoking from an ordinary user: %v", err)
	}
	if !proto.Equal(first, again) {
		t.Errorf("the second revoke answered %v, the first %v", again, first)
	}
	never, err := root.adminRevoke(pia.id)
	if err != nil {
		t.Fatalf("revoking from a user who never was an admin: %v", err)
	}
	if never.GetUser().GetAdmin() || never.GetUser().GetId() != pia.id {
		t.Errorf("revoking from Pia answered %v", never)
	}
	root.requireAuditCount(1)
}

// An admin cannot revoke their own, and stays one.
func TestAnAdminCannotRevokeTheirOwn(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	bo := g.newAdmin("Bo")
	for _, p := range []*gamer{root, bo} {
		_, err := p.adminRevoke(p.id)
		refused(t, err, wantRule(nommiev1.ErrorCode_ERROR_CODE_CANNOT_REVOKE_OWN_ADMIN))
		if !p.adminMe().GetAdmin() {
			t.Errorf("%s was made an ordinary user by a refused revoke", p.name)
		}
		if _, err := p.adminSearch("", 5, ""); err != nil {
			t.Errorf("%s: a call after the refused revoke: %v", p.name, err)
		}
	}
	root.requireAuditCount(0)
}

// An id below 1 is a validation error, and one no user has is USER_NOT_FOUND.
func TestAGrantOrRevokeNamingNoUserIsRefused(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	root := g.newAdmin("Root")
	g.person("Pia")
	calls := map[string]func(int64) error{
		"grant":  func(id int64) error { _, err := root.adminGrant(id); return err },
		"revoke": func(id int64) error { _, err := root.adminRevoke(id); return err },
	}
	for name, call := range calls {
		for _, id := range []int64{0, -1, -1 << 40} {
			refused(t, call(id), wantInvalid("user_id"))
		}
		for _, id := range []int64{1 << 50, 1 << 20} {
			err := call(id)
			params := refusedWith(t, err, connect.CodeNotFound, nommiev1.ErrorCode_ERROR_CODE_USER_NOT_FOUND)
			if params["user_id"] != strconv.FormatInt(id, 10) {
				t.Errorf("%s of %d: user_id = %q, want the id sent", name, id, params["user_id"])
			}
		}
	}
	root.requireAuditCount(0)
}

// A grant or revoke that changed the flag reaches the target's open user
// streams as an account message at once.
func TestAGrantAndARevokeReachTheTargetsStreams(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	root := e.newAdmin("Root")
	ann := e.person("Ann")
	streams := []*userWatcher{e.watchUser(ann, ""), e.watchUser(ann, "")}
	for _, w := range streams {
		w.requireList()
	}

	for _, want := range []bool{true, false} {
		var err error
		if want {
			_, err = root.adminGrant(ann.id)
		} else {
			_, err = root.adminRevoke(ann.id)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range streams {
			m := w.next()
			acc := m.GetAccount()
			if acc == nil {
				t.Fatalf("after a change to admin=%v the stream sent %v, want the account", want, m)
			}
			if acc.GetUser().GetId() != ann.id || acc.GetUser().GetAdmin() != want {
				t.Errorf("the account says %v, want Ann with admin %v", acc.GetUser(), want)
			}
		}
	}
}

// A grant or revoke that changed the flag announces the target's account at
// once, to the user and not the lobby; one that changed nothing, or was
// refused, announces nothing. The stream test above cannot tell an
// announcement from the stream's own check, which finds the change after ten
// seconds of silence.
func TestAGrantAndARevokeAnnounceTheTargetOnlyWhenTheFlagChanged(t *testing.T) {
	t.Parallel()
	g, recorded := newRecordedEnv(t)
	root := g.newAdmin("Root")
	ann := g.person("Ann")
	bo := g.newAdmin("Bo")
	recorded.takeUsers()

	want := func(step string, users ...userAnnouncement) {
		t.Helper()
		if got := recorded.takeUsers(); !slices.Equal(got, users) && (len(got) != 0 || len(users) != 0) {
			t.Errorf("%s: announced %v, want %v", step, got, users)
		}
	}
	forAnn := userAnnouncement{user: ann.id, lobby: notLobby}

	if _, err := root.adminGrant(ann.id); err != nil {
		t.Fatal(err)
	}
	want("a grant to an ordinary user", forAnn)
	if _, err := root.adminGrant(ann.id); err != nil {
		t.Fatal(err)
	}
	want("a grant to an admin")
	if _, err := root.adminGrant(bo.id); err != nil {
		t.Fatal(err)
	}
	want("a grant to an admin made without a grant")
	if _, err := root.adminRevoke(ann.id); err != nil {
		t.Fatal(err)
	}
	want("a revoke from an admin", forAnn)
	if _, err := root.adminRevoke(ann.id); err != nil {
		t.Fatal(err)
	}
	want("a revoke from an ordinary user")
	if _, err := root.adminRevoke(root.id); err == nil {
		t.Fatal("an admin revoked their own")
	}
	want("a refused revoke")
	if _, err := ann.adminGrant(ann.id); err == nil {
		t.Fatal("an ordinary user granted admin")
	}
	want("a refused grant")
}

// After any sequence of grants and revokes made by admins, an admin exists.
func TestSomeAdminAlwaysRemains(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	people := []*gamer{g.newAdmin("P1"), g.person("P2"), g.person("P3"), g.person("P4")}
	byID := map[int64]*gamer{}
	for _, p := range people {
		byID[p.id] = p
	}
	rapid.Check(t, func(rt *rapid.T) {
		steps := rapid.IntRange(1, 12).Draw(rt, "steps")
		for i := range steps {
			admins := g.adminIDsInDatabase()
			if len(admins) == 0 {
				rt.Fatalf("step %d: no admin exists", i)
			}
			actor := byID[rapid.SampledFrom(admins).Draw(rt, "actor")]
			target := rapid.SampledFrom(people).Draw(rt, "target")
			grant := rapid.Bool().Draw(rt, "grant")
			var err error
			if grant {
				_, err = actor.adminGrant(target.id)
			} else {
				_, err = actor.adminRevoke(target.id)
			}
			if err != nil {
				// Only a revoke of one's own may be refused.
				if code := refusedAny(t, err); grant || actor != target || code != nommiev1.ErrorCode_ERROR_CODE_CANNOT_REVOKE_OWN_ADMIN {
					rt.Fatalf("step %d: %s (grant %v, target %s) was refused with %v", i, actor.name, grant, target.name, code)
				}
			}
			if n := len(g.adminIDsInDatabase()); n == 0 {
				rt.Fatalf("step %d: no admin remains after %s (grant %v, target %s)", i, actor.name, grant, target.name)
			}
		}
	})
}

// Two admins who revoke each other, one after the other: the first succeeds,
// the second is no longer an admin, and one admin is left.
func TestTwoAdminsRevokingEachOtherLeaveOne(t *testing.T) {
	t.Parallel()
	g := newGameEnv(t)
	a := g.newAdmin("A")
	b := g.newAdmin("B")
	if _, err := a.adminRevoke(b.id); err != nil {
		t.Fatalf("the first revoke: %v", err)
	}
	_, err := b.adminRevoke(a.id)
	refused(t, err, wantDenied(nommiev1.ErrorCode_ERROR_CODE_NOT_ADMIN))
	if got := g.adminIDsInDatabase(); !slices.Equal(got, []int64{a.id}) {
		t.Errorf("the admins are %v, want only %d", got, a.id)
	}
}
