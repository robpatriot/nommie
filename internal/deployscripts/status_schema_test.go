package deployscripts_test

import (
	"slices"
	"strings"
	"testing"
)

// svSchemaLine runs status and returns what its schema: line says, failing
// unless there is one such line, straight after last deployed:.
func svSchemaLine(t *testing.T, p *pollStage, environment string) string {
	t.Helper()
	// A time zone far from UTC: the line's time is in UTC all the same.
	res := p.runWith([]string{"TZ=Pacific/Auckland"}, "", "status", environment)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	lines := strings.Split(res.stdout, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "schema: ") })
	if at < 1 || !strings.HasPrefix(lines[at-1], "last deployed: ") {
		t.Fatalf("stdout %q; want a schema: line after last deployed:", res.stdout)
	}
	if n := strings.Count(res.stdout, "\nschema: "); n != 1 {
		t.Errorf("stdout %q holds %d schema: lines; want one", res.stdout, n)
	}
	return strings.TrimPrefix(lines[at], "schema: ")
}

// Criterion 18: every form of the schema: line.
func TestStatusSchemaLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, record, fail, want string
	}{
		{"back to a version", "abc123 1767312000 1767225600 v2027.2.1 removal no", "",
			"abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z)"},
		{"back to a version, at the limit, as held", "abc123 1767312000 1767225600 v2027.2.1 limit yes", "",
			"abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z) (tags as held)"},
		{"back to a version, over a first migration", "abc123 1767312000 1767225600 v2027.2.1 first-migration no", "",
			"abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z)"},
		{"every earlier version", "abc123 1767312000 0 all history no", "",
			"abc123 serves every earlier version"},
		{"every earlier version, as held", "abc123-dirty-20270101 1767312000 0 all history yes", "",
			"abc123-dirty-20270101 serves every earlier version (tags as held)"},
		{"no earlier version", "abc123 1767312000 1767312000 none first-migration no", "",
			"abc123 serves no earlier version"},
		{"no earlier version, as held", "abc123 1767312000 1767312000 none removal yes", "",
			"abc123 serves no earlier version (tags as held)"},
		{"no record", "", "", "none"},
		{"a record that cannot be read", "", "psql: error: the server closed the connection", "unknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newStatusStage(t)
			if c.record != "" {
				p.eng.set("DOCKER_SCHEMA_RECORD", c.record)
			}
			if c.fail != "" {
				p.eng.set("DOCKER_SCHEMA_RECORD_FAIL", c.fail)
			}
			if got := svSchemaLine(t, p, plEnv); got != c.want {
				t.Errorf("schema: %q; want %q", got, c.want)
			}
		})
	}
}

// Criterion 18: unknown when Postgres's container cannot be asked, - when not
// deployed, and the line is there for local staging too.
func TestStatusSchemaLineWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	const record = "abc123 1767312000 0 all history no"
	for name, fault := range map[string][2]string{
		"no Postgres container": {"DOCKER_POSTGRES_CONTAINERS", "0"},
		"Docker cannot list":    {"DOCKER_POSTGRES_PS_FAIL", "the listing fails"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newStatusStage(t)
			p.eng.set("DOCKER_SCHEMA_RECORD", record)
			p.eng.set(fault[0], fault[1])
			if got := svSchemaLine(t, p, plEnv); got != "unknown" {
				t.Errorf("schema: %q; want unknown", got)
			}
		})
	}
	t.Run("not deployed", func(t *testing.T) {
		t.Parallel()
		p := newStatusStage(t)
		p.eng.set("DOCKER_SCHEMA_RECORD", record)
		p.eng.set("DOCKER_SERVICES", "kept")
		p.eng.removeService(plBackend)
		if got := svSchemaLine(t, p, plEnv); got != "-" {
			t.Errorf("schema: %q; want -", got)
		}
	})
	t.Run("local staging", func(t *testing.T) {
		t.Parallel()
		p := newStatusStage(t)
		p.eng.set("DOCKER_SCHEMA_RECORD", record)
		p.eng.set("DOCKER_SERVICES", "kept")
		p.eng.setService("nommie-local_backend", service{Image: "nommie-backend:run0", Replicas: 1, Running: 1})
		p.eng.setService("nommie-local_postgres", service{Replicas: 1, Running: 1})
		if got, want := svSchemaLine(t, p, "local"), "abc123 serves every earlier version"; got != want {
			t.Errorf("schema: %q; want %q", got, want)
		}
	})
}
