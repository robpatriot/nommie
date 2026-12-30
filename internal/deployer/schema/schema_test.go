package schema_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/deployer/schema"
)

// when is a commit time, n steps after a fixed instant.
func when(n int) int64 { return 1_700_000_000 + int64(n)*1000 }

func utc(seconds int64) string { return time.Unix(seconds, 0).UTC().Format("2006-01-02T15:04:05Z") }

func TestRecordForm(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]schema.Record{
		"abc 20 10 v2027.2.1 removal no":           {"abc", 20, 10, "v2027.2.1", schema.Removal, false},
		"abc-dirty-1 20 0 all history yes":         {"abc-dirty-1", 20, 0, "all", schema.History, true},
		"abc 20 20 none first-migration no":        {"abc", 20, 20, "none", schema.FirstMigration, false},
		"abc 1767312000 1767225600 v1.0 limit yes": {"abc", 1767312000, 1767225600, "v1.0", schema.Limit, true},
	} {
		got, ok := schema.ParseRecord(line)
		if !ok || got != want || got.String() != line {
			t.Errorf("ParseRecord(%q) = %+v, %v, written %q; want %+v", line, got, ok, got.String(), want)
		}
	}
	for _, line := range []string{
		"", "abc 20 10 v1 removal", "abc 20 10 v1 removal no extra", "abc 20 10 v1 other no",
		"abc 20 10 v1 removal maybe", "abc x 10 v1 removal no", "abc 20 -1 v1 removal no",
		"abc  20 10 v1 removal no", " 20 10 v1 removal no", "abc 20 10 v1 removal no ", "abc 20 10 v1 removal no\n",
	} {
		if got, ok := schema.ParseRecord(line); ok {
			t.Errorf("ParseRecord(%q) = %+v; want no record", line, got)
		}
	}
	if got, ok := schema.ParseBackend("abc 20"); !ok || got != (schema.Backend{Tag: "abc", CommitTime: 20}) {
		t.Errorf("ParseBackend = %+v, %v", got, ok)
	}
	for _, line := range []string{"", "abc", "abc ", " 20", "abc x", "abc -1", "abc 20 1", "abc  20"} {
		if got, ok := schema.ParseBackend(line); ok {
			t.Errorf("ParseBackend(%q) = %+v; want no backend", line, got)
		}
	}
}

func TestSummary(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"abc 1767312000 1767225600 v2027.2.1 removal no":    "abc serves back to v2027.2.1 (2026-01-01T00:00:00Z)",
		"abc 1767312000 1767225600 v2027.2.1 limit yes":     "abc serves back to v2027.2.1 (2026-01-01T00:00:00Z) (tags as held)",
		"abc 1767312000 0 all history no":                   "abc serves every earlier version",
		"abc 1767312000 1767312000 none first-migration no": "abc serves no earlier version",
		"abc 1767312000 1767312000 none removal yes":        "abc serves no earlier version (tags as held)",
	} {
		r, ok := schema.ParseRecord(line)
		if got := r.Summary(); !ok || got != want {
			t.Errorf("Summary of %q = %q (read %v); want %q", line, got, ok, want)
		}
	}
}

func build(tag string, at int, boundary int64, name string, reason schema.Reason) schema.Record {
	return schema.Record{Tag: tag, CommitTime: when(at), BoundaryTime: boundary, BoundaryName: name, Reason: reason}
}

// Worked examples of the rule, with a refusal's whole wording for each shape
// it takes. A refusal of "" means the deploy is allowed.
func TestServesExamples(t *testing.T) {
	t.Parallel()
	target := func(at, b int, name string, reason schema.Reason) schema.Record {
		return build("targettag", at, when(b), name, reason)
	}
	stored := func(at, b int, name string, reason schema.Reason) *schema.Record {
		r := build("storedtag", at, when(b), name, reason)
		return &r
	}
	all := func(at int) schema.Record { return build("targettag", at, 0, "all", schema.History) }
	allStored := build("storedtag", 5, 0, "all", schema.History)
	running := func(at int) *schema.Backend { return &schema.Backend{Tag: "runtag", CommitTime: when(at)} }

	backend := func(at int) string { return "the backend running now, runtag (" + utc(when(at)) + ")," }
	deploying := func(at int) string { return "the version to deploy, targettag (" + utc(when(at)) + ")," }
	const (
		ofTarget = " cannot run on the schema of targettag, the version to deploy, which serves "
		ofStored = " cannot run on the schema of storedtag, the newest migrated into this database, which serves "
		removal  = "; reason removal: the next older version reads what the schema has removed. "
		limit    = "; reason limit: no older version was compared. "
		first    = "; reason first-migration: the next older version has another first migration. "
		newDB    = `Start again with a new database: docs/operator-guide.md, "Start again with a new database"`
		reset    = "Reset local staging, which loses its data: scripts/staging reset"
	)
	back := func(b int) string { return "versions back to v2027.1.2 (" + utc(when(b)) + ")" }
	none := func(b int) string { return "no earlier version (boundary none, " + utc(when(b)) + ")" }

	for _, c := range []struct {
		name        string
		environment string
		running     *schema.Backend
		target      schema.Record
		stored      *schema.Record
		refusal     string
	}{
		{"a first deploy", "staging", nil, target(5, 5, "none", schema.FirstMigration), nil, ""},
		{"the next version", "staging", running(2), target(3, 2, "v2027.1.2", schema.Removal), stored(2, 1, "v2027.1.1", schema.Removal), ""},
		{"a rollback to the version before", "staging", running(2), all(1), stored(2, 1, "v2027.1.1", schema.Removal), ""},
		{"the running backend at the boundary", "staging", running(2), target(5, 2, "v2027.1.2", schema.Removal), nil, ""},
		{"a target at the stored boundary", "staging", nil, all(2), stored(5, 2, "v2027.1.2", schema.Removal), ""},
		{"same second, the target's counts", "staging", running(1), all(5), stored(5, 5, "none", schema.Removal), ""},
		{"an older stored record does not count", "staging", running(2), target(5, 2, "v2027.1.2", schema.Removal), stored(3, 3, "none", schema.Removal), ""},
		{"the running backend before the boundary", "staging", running(1), target(5, 2, "v2027.1.2", schema.Removal), nil,
			backend(1) + ofTarget + back(2) + removal + "Deploy a version from v2027.1.2 onwards first, which targettag serves"},
		{"a skip past the limit", "staging", running(1), target(15, 5, "v2027.1.2", schema.Limit), stored(1, 0, "v2027.1.0", schema.Removal),
			backend(1) + ofTarget + back(5) + limit + "Deploy a version from v2027.1.2 onwards first, which targettag serves"},
		{"a skip with no version before", "staging", running(1), target(5, 5, "none", schema.Removal), nil,
			backend(1) + ofTarget + none(5) + removal + "No version can be deployed first: release one that keeps what targettag removed and no longer reads it, deploy that, then this"},
		{"same second, the target's refuses", "staging", running(1), target(5, 5, "none", schema.Removal), &allStored,
			backend(1) + ofTarget + none(5) + removal + "No version can be deployed first: release one that keeps what targettag removed and no longer reads it, deploy that, then this"},
		{"over another first migration", "staging", running(1), target(5, 2, "v2027.1.2", schema.FirstMigration), nil,
			backend(1) + ofTarget + back(2) + first + newDB},
		{"over another first migration, local", "local", running(1), target(5, 2, "v2027.1.2", schema.FirstMigration), nil,
			backend(1) + ofTarget + back(2) + first + reset},
		{"a rollback too far", "staging", running(5), all(1), stored(5, 2, "v2027.1.2", schema.Removal),
			deploying(1) + ofStored + back(2) + removal + "Deploy a version from v2027.1.2 onwards instead"},
		{"a rollback from a schema that serves none", "staging", running(5), all(1), stored(5, 5, "none", schema.Removal),
			deploying(1) + ofStored + none(5) + removal + "Deploy a version from storedtag onwards instead"},
		{"both too old", "staging", running(1), all(1), stored(5, 2, "v2027.1.2", schema.Removal),
			backend(1) + " and " + deploying(1) + ofStored + back(2) + removal + "Deploy a version from v2027.1.2 onwards instead"},
		{"no backend, a target too old", "staging", nil, all(1), stored(5, 2, "v2027.1.2", schema.Removal),
			deploying(1) + ofStored + back(2) + removal + "Deploy a version from v2027.1.2 onwards instead"},
		{"only the backend too old for the newer schema", "staging", running(1), all(3), stored(5, 2, "v2027.1.2", schema.Removal),
			backend(1) + ofStored + back(2) + removal + "Deploy a version from v2027.1.2 onwards instead"},
	} {
		v := schema.Serves(c.environment, c.running, c.target, c.stored)
		if v.Allowed != (c.refusal == "") || v.Refusal != c.refusal || len(v.Warnings) != 0 {
			t.Errorf("%s: %+v; want the refusal %q and no warning", c.name, v, c.refusal)
		}
	}
}

// A warning when the record of the schema or of the target was made with
// --tags-as-held, and none for a record that is neither.
func TestServesWarnsOfTagsAsHeld(t *testing.T) {
	t.Parallel()
	warning := func(tag string) string {
		return "the record of " + tag + " was made from the tags its checkout held (--tags-as-held), so it may miss a version the schema does not serve"
	}
	for _, c := range []struct {
		name                   string
		targetAt, storedAt     int
		targetHeld, storedHeld bool
		want                   []string
	}{
		{"neither", 5, 3, false, false, nil},
		{"the target, which is the schema", 5, 3, true, false, []string{warning("targettag")}},
		{"the target, under a newer schema", 3, 5, true, false, []string{warning("targettag")}},
		{"the newer stored record", 3, 5, false, true, []string{warning("storedtag")}},
		{"both", 3, 5, true, true, []string{warning("storedtag"), warning("targettag")}},
		{"an older stored record", 5, 3, false, true, nil},
	} {
		target := build("targettag", c.targetAt, 0, "all", schema.History)
		stored := build("storedtag", c.storedAt, 0, "all", schema.History)
		target.TagsAsHeld, stored.TagsAsHeld = c.targetHeld, c.storedHeld
		v := schema.Serves("local", nil, target, &stored)
		if !v.Allowed || !slices.Equal(v.Warnings, c.want) {
			t.Errorf("%s: %+v; want allowed with %q", c.name, v, c.want)
		}
	}
}

func drawRecord(rt *rapid.T, label, tag, version string) schema.Record {
	at := rapid.IntRange(1, 7).Draw(rt, label+" time")
	r := schema.Record{Tag: tag, CommitTime: when(at), TagsAsHeld: rapid.Bool().Draw(rt, label+" held")}
	r.Reason = rapid.SampledFrom([]schema.Reason{schema.History, schema.Removal, schema.Limit, schema.FirstMigration}).Draw(rt, label+" reason")
	switch {
	case r.Reason == schema.History:
		r.BoundaryName = "all"
	case r.Reason != schema.Limit && rapid.Bool().Draw(rt, label+" none passed"):
		r.BoundaryTime, r.BoundaryName = r.CommitTime, "none"
	default:
		r.BoundaryTime, r.BoundaryName = when(rapid.IntRange(1, at).Draw(rt, label+" boundary")), version
	}
	return r
}

// The schema left is that of the newer, by commit time, of the target and the
// stored record; it must serve the target and any running backend.
func TestServesProperty(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		environment := rapid.SampledFrom([]string{"local", "staging", "prod"}).Draw(rt, "environment")
		var running *schema.Backend
		if rapid.Bool().Draw(rt, "a backend runs") {
			running = &schema.Backend{Tag: "runtag", CommitTime: when(rapid.IntRange(1, 7).Draw(rt, "running time"))}
		}
		target := drawRecord(rt, "target", "targettag", "v2027.1.7")
		var stored *schema.Record
		if rapid.Bool().Draw(rt, "a schema record") {
			s := drawRecord(rt, "stored", "storedtag", "v2027.1.8")
			stored = &s
		}
		left := target
		if stored != nil && stored.CommitTime > target.CommitTime {
			left = *stored
		}
		backendUnserved := running != nil && running.CommitTime < left.BoundaryTime
		targetUnserved := target.CommitTime < left.BoundaryTime

		v := schema.Serves(environment, running, target, stored)
		input := func() string {
			return "running " + utcOf(running) + ", target " + target.String() + ", stored " + lineOf(stored)
		}
		if v.Allowed == (backendUnserved || targetUnserved) {
			rt.Fatalf("%s: %+v", input(), v)
		}
		if v.Allowed {
			held := left.TagsAsHeld || target.TagsAsHeld
			if v.Refusal != "" || held == (len(v.Warnings) == 0) {
				rt.Fatalf("%s: %+v; want a warning: %v", input(), v, held)
			}
			return
		}
		want := []string{left.Tag, left.BoundaryName, utc(left.BoundaryTime), string(left.Reason)}
		if backendUnserved {
			want = append(want, running.Tag, utc(running.CommitTime))
		}
		if targetUnserved {
			want = append(want, target.Tag, utc(target.CommitTime))
		}
		for _, part := range want {
			if !strings.Contains(v.Refusal, part) {
				rt.Fatalf("%s: refusal %q does not give %q", input(), v.Refusal, part)
			}
		}
		if running != nil && !backendUnserved && strings.Contains(v.Refusal, running.Tag) {
			rt.Fatalf("%s: refusal %q names a backend that is served", input(), v.Refusal)
		}
	})
}

func utcOf(b *schema.Backend) string {
	if b == nil {
		return "none"
	}
	return utc(b.CommitTime)
}

func lineOf(r *schema.Record) string {
	if r == nil {
		return "none"
	}
	return r.String()
}
