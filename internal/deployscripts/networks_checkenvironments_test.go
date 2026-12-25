package deployscripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// networkEdit changes one stack file: it replaces from, which the file holds
// once, with to, or with from empty appends to to the file.
type networkEdit struct{ file, from, to string }

// checkWithEdit runs scripts/check-environments on a copy of the stacks with
// the edits made, in order, and requires that it fails with exit code 1.
func checkWithEdit(t *testing.T, edits ...networkEdit) string {
	t.Helper()
	changes := map[string]func(string) string{}
	for _, edit := range edits {
		before := changes[edit.file]
		changes[edit.file] = func(body string) string {
			if before != nil {
				body = before(body)
			}
			if edit.from == "" {
				return body + edit.to
			}
			if strings.Count(body, edit.from) != 1 {
				t.Fatalf("%s does not hold %q once", edit.file, edit.from)
			}
			return strings.Replace(body, edit.from, edit.to, 1)
		}
	}
	out, err := runCheckEnvironmentsWithChanges(t, changes)
	if err == nil {
		t.Fatalf("check-environments passed\n%s", out)
	}
	wantExitOne(t, out, err)
	return out
}

// scripts/check-environments fails, naming the service, when a service of the
// main stack or a job is on a network too many, on a wrong one, or names none.
func TestCheckEnvironmentsRequiresEachServicesNetworks(t *testing.T) {
	const (
		backend = "    networks: [default, edge]\n"
		caddy   = "    networks: [edge, grafana]\n"
		poller  = "    networks: [poller]\n"
		only    = "    networks: [default]\n"
		// A further network for a job's stack to declare.
		migrateDeclared = "  default:\n    name: ${STACK:?}_default\n    external: true\n"
		migrateOther    = migrateDeclared + "  other:\n    name: ${STACK:?}_edge\n    external: true\n"
		publishDeclared = "    internal: true\n"
		publishOther    = publishDeclared + "  other:\n    internal: true\n"
		fakeEdge        = "      edge:\n        aliases: [fakeidp.localhost]\n"
		fakeGrafana     = "      # Grafana reaches the token endpoint at the address the browser uses.\n      grafana:\n        aliases: [fakeidp.localhost]\n"
	)
	// The services of stack.yaml and postgres.yaml are in both main stacks,
	// and the migration in both of its own.
	everywhere := []string{
		"local main backend", "local main caddy", "local main fakeidp", "local main poller", "local main postgres",
		"local migration migrate",
		"public main backend", "public main caddy", "public main poller", "public main postgres",
		"public migration migrate",
		"publish publish",
	}
	// The script reports every fault it finds, so one run makes the same
	// mistake with every service.
	cases := []struct {
		name  string
		edits []networkEdit
		named []string // "<stack> <service>", sorted
	}{
		{"one too many", []networkEdit{
			{"postgres.yaml", only, "    networks: [default, poller]\n"},
			{"stack.yaml", backend, "    networks: [default, edge, poller]\n"},
			{"stack.yaml", caddy, "    networks: [default, edge, grafana]\n"},
			{"stack.yaml", poller, "    networks: [default, poller]\n"},
			{"stack.local.yaml", fakeEdge, fakeEdge + "      default:\n"},
			{"migrate.yaml", only, "    networks: [default, other]\n"},
			{"migrate.yaml", migrateDeclared, migrateOther},
			{"publish.yaml", only, "    networks: [default, other]\n"},
			{"publish.yaml", publishDeclared, publishOther},
		}, everywhere},
		{"a wrong one", []networkEdit{
			{"postgres.yaml", only, "    networks: [edge]\n"},
			{"stack.yaml", backend, "    networks: [default, poller]\n"},
			{"stack.yaml", caddy, "    networks: [default, grafana]\n"},
			{"stack.yaml", poller, "    networks: [edge]\n"},
			{"stack.local.yaml", fakeEdge, "      default:\n        aliases: [fakeidp.localhost]\n"},
			{"migrate.yaml", only, "    networks: [other]\n"},
			{"migrate.yaml", migrateDeclared, migrateOther},
			{"publish.yaml", only, "    networks: [other]\n"},
			{"publish.yaml", publishDeclared, publishOther},
		}, everywhere},
		{"none named", []networkEdit{
			{"postgres.yaml", only, ""},
			{"stack.yaml", backend, ""},
			{"stack.yaml", caddy, ""},
			{"stack.yaml", poller, ""},
			{"stack.local.yaml", "    networks:\n      # The backends reach it here.\n" + fakeEdge + fakeGrafana, ""},
			{"migrate.yaml", only, ""},
			{"publish.yaml", only, ""},
		}, everywhere},
		{"one too few", []networkEdit{{"stack.yaml", backend, only}},
			[]string{"local main backend", "public main backend"}},
		{"one more in the local files", []networkEdit{
			{"stack.local.yaml", "  backend:\n", "  backend:\n    networks: [poller]\n"},
			{"stack.local.yaml", "  caddy:\n", "  caddy:\n    networks: [default]\n"},
			{"stack.local.yaml", "  fakeidp:\n", "  poller:\n    networks: [default]\n  fakeidp:\n"},
			{"migrate.local.yaml", "  migrate:\n", "  migrate:\n    networks: [other]\n"},
			{"migrate.local.yaml", "", "\nnetworks:\n  other:\n    name: ${STACK:?}_edge\n    external: true\n"},
		}, []string{"local main backend", "local main caddy", "local main poller", "local migration migrate"}},
		{"one more in the public file", []networkEdit{
			{"stack.public.yaml", "  backend:\n", "  backend:\n    networks: [poller]\n"},
			{"stack.public.yaml", "  caddy:\n", "  caddy:\n    networks: [default]\n"},
			{"stack.public.yaml", "  poller:\n", "  poller:\n    networks: [default]\n"},
		}, []string{"public main backend", "public main caddy", "public main poller"}},
	}
	faulted := regexp.MustCompile(`(?m)^check-environments: the (.+) stack's (\S+) (?:is on the networks|names no network)`)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, c.edits...)
			var got []string
			for _, m := range faulted.FindAllStringSubmatch(out, -1) {
				got = append(got, m[1]+" "+m[2])
			}
			slices.Sort(got)
			if !slices.Equal(got, c.named) {
				t.Errorf("check-environments said\n%s\nit names %q over their networks; want %q", out, got, c.named)
			}
		})
	}
}

// scripts/check-environments fails when a network of the site other than
// Grafana's is attachable.
func TestCheckEnvironmentsRefusesAnAttachableNetwork(t *testing.T) {
	const attachable = "    attachable: true\n"
	data := "    name: ${STACK:?}_default\n"
	cases := []struct {
		name string
		edit networkEdit
	}{
		// stack.yaml's definition of the network is the one the two files of
		// the main stack make.
		{"the data network", networkEdit{"stack.yaml", data, data + attachable}},
		{"the poller's network", networkEdit{"stack.yaml", "    name: ${STACK:?}_poller\n", "    name: ${STACK:?}_poller\n" + attachable}},
		{"the publish step's network", networkEdit{"publish.yaml", "    internal: true\n", "    internal: true\n" + attachable}},
		{"the data network, locally", networkEdit{"stack.local.yaml", "", "\nnetworks:\n  default:\n" + attachable}},
		{"the poller's network, in public", networkEdit{"stack.public.yaml", "", "\nnetworks:\n  poller:\n" + attachable}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, c.edit)
			if !regexp.MustCompile(`(?m)^check-environments: .*attachable`).MatchString(out) {
				t.Errorf("check-environments said\n%s\nwant it to say a network is attachable", out)
			}
		})
	}
}
