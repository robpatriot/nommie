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
		"abc x 10 v1 removal no", "abc 20 10 v1 removal no\n",
	} {
		if got, ok := schema.ParseRecord(line); ok {
			t.Errorf("ParseRecord(%q) = %+v; want no record", line, got)
		}
	}
	if got, ok := schema.ParseBackend("abc 20"); !ok || got != (schema.Backend{Tag: "abc", CommitTime: 20}) {
		t.Errorf("ParseBackend = %+v, %v", got, ok)
	}
	for _, line := range []string{"", "abc", " 20", "abc x", "abc -1", "abc 20 1"} {
		if got, ok := schema.ParseBackend(line); ok {
			t.Errorf("ParseBackend(%q) = %+v; want no backend", line, got)
		}
	}
}

func TestSummary(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"abc 1767312000 1767225600 v2027.2.1 limit yes":     "abc serves back to v2027.2.1 (2026-01-01T00:00:00Z) (tags as held)",
		"abc 1767312000 0 all history no":                   "abc serves every earlier version",
		"abc 1767312000 1767312000 none first-migration no": "abc serves no earlier version",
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

// What a refusal tells the operator to do, for each way out there is. Which
// deploys are refused is TestServesProperty's.
func TestARefusalSaysWhatToDo(t *testing.T) {
	t.Parallel()
	running := &schema.Backend{Tag: "runtag", CommitTime: when(1)}
	target := func(at, b int, name string, reason schema.Reason) schema.Record {
		return build("targettag", at, when(b), name, reason)
	}
	all := build("targettag", 1, 0, "all", schema.History)
	back := build("storedtag", 5, when(2), "v2027.1.2", schema.Removal)
	none := build("storedtag", 5, when(5), "none", schema.Removal)
	for _, c := range []struct {
		name, environment string
		target            schema.Record
		stored            *schema.Record
		remedy            string
	}{
		{"a step between", "staging", target(5, 2, "v2027.1.2", schema.Removal), nil, "from v2027.1.2 onwards first"},
		{"no step between", "staging", target(5, 5, "none", schema.Removal), nil, "keeps what targettag removed"},
		{"another first migration", "staging", target(5, 2, "v2027.1.2", schema.FirstMigration), nil, "docs/operator-guide.md"},
		{"another first migration, local", "local", target(5, 2, "v2027.1.2", schema.FirstMigration), nil, "scripts/staging reset"},
		{"a rollback too far", "staging", all, &back, "from v2027.1.2 onwards instead"},
		{"a rollback from a schema that serves none", "staging", all, &none, "from storedtag onwards instead"},
	} {
		if v := schema.Serves(c.environment, running, c.target, c.stored); v.Allowed || !strings.Contains(v.Refusal, c.remedy) {
			t.Errorf("%s: %+v; want a refusal that says %q", c.name, v, c.remedy)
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
			// One warning for the schema left, and one for the target when that is
			// another, where its record was made with --tags-as-held.
			var held []string
			if left.TagsAsHeld {
				held = append(held, left.Tag)
			}
			if target.TagsAsHeld && left.Tag != target.Tag {
				held = append(held, target.Tag)
			}
			if v.Refusal != "" || !slices.EqualFunc(v.Warnings, held, strings.Contains) {
				rt.Fatalf("%s: %+v; want warnings of %q", input(), v, held)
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
