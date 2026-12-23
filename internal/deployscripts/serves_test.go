package deployscripts_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// These tests run the real deploy/scripts/serves, the rule that
// deploy/scripts/deploy and deploy/scripts/poll share.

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

// record is the record as deploy/scripts/serves takes it.
func (b svBuild) record() string {
	return strings.Join([]string{b.tag, strconv.FormatInt(b.at, 10), strconv.FormatInt(b.boundary, 10), b.name, b.reason, svYesNo(b.held)}, " ")
}

// svRunning is the backend running now.
type svRunning struct {
	tag string
	at  int64
}

func (r *svRunning) arg() string {
	if r == nil {
		return ""
	}
	return r.tag + " " + strconv.FormatInt(r.at, 10)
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

func (v svVerdict) allowed() bool { return !v.rUnserved && !v.tUnable }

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

// svCheckServes runs the rule and compares it with the specification's.
func svCheckServes(t svFatal, st *stage, environment string, running *svRunning, target svBuild, stored *svBuild) {
	t.Helper()
	h := ""
	if stored != nil {
		h = stored.record()
	}
	res := run(st.root, st.env(), "", st.deploy+"/scripts/serves", environment, running.arg(), target.record(), h)
	v := svJudge(running, target, stored)
	lines := strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n")
	input := "running " + strconv.Quote(running.arg()) + ", target " + strconv.Quote(target.record()) + ", stored " + strconv.Quote(h)
	if v.allowed() {
		if res.code != 0 || lines[0] != "allowed" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want allowed", input, res.code, res.stdout, res.stderr)
			return
		}
		warned := v.n.held || target.held
		if warned != (len(lines) > 1) {
			t.Errorf("%s: stdout %q; want a warning: %v", input, res.stdout, warned)
		}
		for _, line := range lines[1:] {
			if !strings.Contains(line, "tags-as-held") {
				t.Errorf("%s: warning %q does not name --tags-as-held", input, line)
			}
		}
		return
	}
	if res.code != 1 {
		t.Errorf("%s: exit %d, stdout %q, stderr %q; want 1, refused", input, res.code, res.stdout, res.stderr)
		return
	}
	svCheckMessage(t, environment, res.stdout, running, target, stored)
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

// Criteria 7, 14, 19 and 20: the rule, by example.
func TestServesExamples(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	for _, environment := range environments {
		for _, c := range svCases() {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				if got := svJudge(c.running, c.target, c.stored).allowed(); got != c.allowed {
					t.Fatalf("the test's own rule says allowed %v; the example says %v", got, c.allowed)
				}
				svCheckServes(t, st, environment, c.running, c.target, c.stored)
			})
		}
	}
}

// Criterion 9: a warning when the record of N or T was made with
// --tags-as-held, and none for a record that is neither.
func TestServesWarnsOfTagsAsHeld(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	for _, c := range []struct {
		name                 string
		targetAt, storedAt   int
		targetHeld, heldKept bool
	}{
		{"neither", 5, 3, false, false},
		{"the target, which is the schema", 5, 3, true, false},
		{"the target, under a newer schema", 3, 5, true, false},
		{"the newer stored record", 3, 5, false, true},
		{"both", 3, 5, true, true},
		{"an older stored record", 5, 3, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			target := svBuild{"targettag", svAt(c.targetAt), 0, "all", "history", c.targetHeld}
			stored := svBuild{"storedtag", svAt(c.storedAt), 0, "all", "history", c.heldKept}
			svCheckServes(t, st, "local", nil, target, &stored)
		})
	}
}

func svDrawBuild(rt *rapid.T, label, tag, version string) svBuild {
	at := rapid.IntRange(1, 7).Draw(rt, label+" time")
	b := svBuild{tag: tag, at: svAt(at), held: rapid.Bool().Draw(rt, label+" held")}
	b.reason = rapid.SampledFrom([]string{"history", "removal", "limit", "first-migration"}).Draw(rt, label+" reason")
	switch {
	case b.reason == "history":
		b.boundary, b.name = 0, "all"
	case b.reason != "limit" && rapid.Bool().Draw(rt, label+" none passed"):
		b.boundary, b.name = b.at, "none"
	default:
		b.boundary, b.name = svAt(rapid.IntRange(1, at).Draw(rt, label+" boundary")), version
	}
	return b
}

// Criteria 7, 9, 14 and 20: for any running backend, target and schema
// record, the verdict is that of the specification's definition of N, R and T,
// and a refusal gives its parts.
func TestServesProperty(t *testing.T) {
	t.Parallel()
	st := newStage(t)
	rapid.Check(t, func(rt *rapid.T) {
		environment := rapid.SampledFrom(slices.Clone(environments)).Draw(rt, "environment")
		var running *svRunning
		if rapid.Bool().Draw(rt, "a backend runs") {
			running = &svRunning{"runtag", svAt(rapid.IntRange(1, 7).Draw(rt, "running time"))}
		}
		target := svDrawBuild(rt, "target", "targettag", "v2027.1.7")
		var stored *svBuild
		if rapid.Bool().Draw(rt, "a schema record") {
			s := svDrawBuild(rt, "stored", "storedtag", "v2027.1.8")
			stored = &s
		}
		svCheckServes(rt, st, environment, running, target, stored)
	})
}
