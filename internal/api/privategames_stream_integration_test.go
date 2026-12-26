//go:build integration

package api_test

import (
	"testing"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

func TestWatchingALockedGame(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	hana, sid, root := e.person("Hana"), e.person("Sid"), e.person("Root")
	root.makeAdmin()
	id, code := hana.createLocked("table")

	e.watch(sid, id, 0).failed(wantLocked)
	// Holding the current version changes nothing.
	e.watch(sid, id, hana.current(id)).failed(wantLocked)

	for _, p := range []*gamer{hana, root} {
		requireSnapshot(t, p.name, e.watch(p, id, 0).nextSnapshot(), p.game(id))
	}
	sid.mustEnter(id, code)
	requireSnapshot(t, "Sid", e.watch(sid, id, 0).nextSnapshot(), sid.game(id))
}

// The removed person's stream ends; everyone else's goes on, and those seated
// are sent the new code. The removal is made through one server and heard by
// streams held by another too.
func TestARemovalEndsTheRemovedPersonsStreamAlone(t *testing.T) {
	t.Parallel()
	e := newStreamEnv(t)
	other := e.elsewhere()
	hana, ben, cat := e.person("Hana"), e.person("Ben"), e.person("Cat")
	sid, root := e.person("Sid"), e.person("Root")
	id, code := hana.createLocked("table")
	for _, p := range []*gamer{ben, cat, sid, root} {
		p.mustEnter(id, code)
	}
	join(ben, id)
	join(cat, id)
	join(root, id)
	root.makeAdmin()
	v := hana.current(id)

	removed := []*watcher{e.watch(ben, id, 0), other.watch(ben.through(other), id, 0)}
	others := map[*gamer]*watcher{hana: e.watch(hana, id, 0), cat: other.watch(cat.through(other), id, 0), sid: e.watch(sid, id, 0), root: e.watch(root, id, 0)}
	for _, w := range removed {
		w.snapshotAt(v, nil)
	}
	for _, w := range others {
		w.snapshotAt(v, nil)
	}

	v = gok(hana, e.client.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: ben.id}).GetVersion()
	for _, w := range removed {
		w.failed(wantLocked)
	}
	next := hana.game(id).GetJoinCode()
	if next == code {
		t.Fatalf("the code %q did not change", code)
	}
	for p, w := range others {
		s := w.snapshotAt(v, nil)
		want := ""
		if p == hana || p == cat || p == root {
			want = next
		}
		if s.GetJoinCode() != want {
			t.Errorf("%s is sent the code %q, want %q", p.name, s.GetJoinCode(), want)
		}
	}

	// A removed admin's stream goes on.
	v = gok(hana, e.client.RemovePlayer, &nommiev1.RemovePlayerRequest{GameId: id, Version: v, UserId: root.id}).GetVersion()
	for _, w := range others {
		w.snapshotAt(v, nil)
	}
	root.game(id)
}
