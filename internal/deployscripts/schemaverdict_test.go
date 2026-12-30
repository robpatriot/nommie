package deployscripts_test

import (
	"strconv"
	"strings"
	"time"
)

// The rule for which versions a schema serves, written apart from the
// program's own, for the tests of the scripts that ask it.

// svBuild is a version's record. A commit time, svAt(n), is n steps after a
// fixed instant.
type svBuild struct {
	tag          string
	at, boundary int64 // commit times in seconds
	name, reason string
	held         bool
}

func svAt(n int) int64 { return 1_700_000_000 + int64(n)*1000 }

func svYesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// record is the record as serves takes it.
func (b svBuild) record() string {
	return strings.Join([]string{b.tag, strconv.FormatInt(b.at, 10), strconv.FormatInt(b.boundary, 10), b.name, b.reason, svYesNo(b.held)}, " ")
}

// svRunning is the backend running now.
type svRunning struct {
	tag string
	at  int64
}

// svVerdict is the rule as the specification states it: N is the newer of H
// and T by commit time, T without H and when the two are equal; N serves X
// when X's commit time is at or after N's boundary; the deploy goes on when N
// serves T, and serves R when there is an R.
type svVerdict struct {
	n                  svBuild
	nIsTarget          bool
	rUnserved, tUnable bool
}

func svJudge(running *svRunning, target svBuild, stored *svBuild) svVerdict {
	v := svVerdict{n: target, nIsTarget: true}
	if stored != nil && stored.at > target.at {
		v.n, v.nIsTarget = *stored, false
	}
	v.tUnable = target.at < v.n.boundary
	v.rUnserved = running != nil && running.at < v.n.boundary
	return v
}

// svHasTime says whether the message gives the commit time, as a UTC time or
// as seconds: the specification fixes no form for it in a refusal.
func svHasTime(message string, at int64) bool {
	return strings.Contains(message, time.Unix(at, 0).UTC().Format("2006-01-02T15:04:05Z")) ||
		strings.Contains(message, strconv.FormatInt(at, 10))
}

type svFatal interface {
	Helper()
	Errorf(format string, args ...any)
}

// svCheckMessage checks the parts criterion 7, as the plan's notes amend it,
// puts in a refusal.
func svCheckMessage(t svFatal, environment, message string, running *svRunning, target svBuild, stored *svBuild) {
	t.Helper()
	v := svJudge(running, target, stored)
	want := func(part, what string) {
		t.Helper()
		if !strings.Contains(message, part) {
			t.Errorf("refusal %q does not give %s, %q", message, what, part)
		}
	}
	wantTime := func(at int64, what string) {
		t.Helper()
		if !svHasTime(message, at) {
			t.Errorf("refusal %q does not give %s, %d", message, what, at)
		}
	}
	if v.rUnserved {
		want(running.tag, "the running backend's tag")
		wantTime(running.at, "the running backend's commit time")
	} else if running != nil && strings.Contains(message, running.tag) {
		t.Errorf("refusal %q names the running backend %s, which is served", message, running.tag)
	}
	if v.tUnable {
		want(target.tag, "the target's tag")
		wantTime(target.at, "the target's commit time")
	}
	want(v.n.tag, "the tag of the schema's build")
	want(v.n.name, "the boundary's name")
	wantTime(v.n.boundary, "the boundary's time")
	want(v.n.reason, "the reason the walk stopped")

	const reset, again = "scripts/staging reset", "Start again with a new database"
	if v.n.reason == "first-migration" {
		remedy, other := again, reset
		if environment == "local" {
			remedy, other = reset, again
		}
		want(remedy, "the way out")
		if strings.Contains(message, other) {
			t.Errorf("refusal %q for %s advises %q", message, environment, other)
		}
		return
	}
	for _, other := range []string{reset, again} {
		if strings.Contains(message, other) {
			t.Errorf("refusal %q with reason %s advises %q", message, v.n.reason, other)
		}
	}
	switch {
	case v.tUnable:
		// No deploy made first helps: deploy something else instead.
		from := v.n.name
		if from == "none" {
			from = v.n.tag
		}
		want(from, "the oldest thing to deploy instead")
		want("instead", "that it is deployed instead")
		if v.n.name != "none" {
			want(v.n.name+" onwards", "the advice")
		}
	case v.nIsTarget && v.n.name == "none":
		want("release", "that a version is released first")
		if strings.Contains(message, "onwards") {
			t.Errorf("refusal %q names a version to deploy, and there is none", message)
		}
	case v.nIsTarget:
		want(v.n.name+" onwards", "the advice")
		want("first", "that it is deployed first")
		if strings.Contains(message, "instead") {
			t.Errorf("refusal %q advises another target, and a step before this one helps", message)
		}
	}
	// A schema newer than the target that serves it and not the running
	// backend: the specification gives no advice for it.
}

// svCase is a worked example of the rule.
type svCase struct {
	name    string
	running *svRunning
	target  svBuild
	stored  *svBuild
	allowed bool
}

func svCases() []svCase {
	r := func(n int) *svRunning { return &svRunning{"runtag", svAt(n)} }
	// The target and the stored record, at time n, serving back to time b.
	target := func(n, b int, name, reason string) svBuild {
		return svBuild{tag: "targettag", at: svAt(n), boundary: svAt(b), name: name, reason: reason}
	}
	stored := func(n, b int, name, reason string) *svBuild {
		return &svBuild{tag: "storedtag", at: svAt(n), boundary: svAt(b), name: name, reason: reason}
	}
	all := func(tag string, n int) svBuild {
		return svBuild{tag: tag, at: svAt(n), boundary: 0, name: "all", reason: "history"}
	}
	allStored := all("storedtag", 5)
	return []svCase{
		{"a first deploy", nil, target(5, 5, "none", "first-migration"), nil, true},
		{"the next version", r(2), target(3, 2, "v2027.1.2", "removal"), stored(2, 1, "v2027.1.1", "removal"), true},
		{"a rollback to the version before", r(2), all("targettag", 1), stored(2, 1, "v2027.1.1", "removal"), true},
		{"the running backend at the boundary", r(2), target(5, 2, "v2027.1.2", "removal"), nil, true},
		{"the running backend before the boundary", r(1), target(5, 2, "v2027.1.2", "removal"), nil, false},
		{"a skip past the limit", r(1), target(15, 5, "v2027.1.5", "limit"), stored(1, 0, "v2027.1.0", "removal"), false},
		{"a skip with no version before", r(1), target(5, 5, "none", "removal"), nil, false},
		{"a skip over another first migration", r(1), target(5, 2, "v2027.1.2", "first-migration"), nil, false},
		{"a rollback too far", r(5), all("targettag", 1), stored(5, 2, "v2027.1.2", "removal"), false},
		{"a rollback too far, at the limit", r(5), all("targettag", 1), stored(5, 2, "v2027.1.2", "limit"), false},
		{"a rollback from a schema that serves none", r(5), all("targettag", 1), stored(5, 5, "none", "removal"), false},
		{"a rollback over another first migration", r(5), all("targettag", 1), stored(5, 5, "none", "first-migration"), false},
		{"a target and a backend both too old", r(1), all("targettag", 1), stored(5, 2, "v2027.1.2", "removal"), false},
		{"a backend too old for the newer schema, the target served", r(1), all("targettag", 3), stored(5, 2, "v2027.1.2", "removal"), false},
		{"no backend, a target older than the schema serves", nil, all("targettag", 1), stored(5, 2, "v2027.1.2", "removal"), false},
		{"a target at the stored boundary", nil, all("targettag", 2), stored(5, 2, "v2027.1.2", "removal"), true},
		{"the stored record of the same second, the target's counts", r(1), all("targettag", 5), stored(5, 5, "none", "removal"), true},
		{"the stored record of the same second, the target's refuses", r(1), target(5, 5, "none", "removal"), &allStored, false},
		{"an older stored record does not count", r(2), target(5, 2, "v2027.1.2", "removal"), stored(3, 3, "none", "removal"), true},
	}
}
