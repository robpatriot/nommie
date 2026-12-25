package deployscripts_test

import (
	"regexp"
	"strings"
	"testing"
)

// networkEdit changes one stack file: it replaces from, which the file holds
// once, with to, or with from empty appends to to the file.
type networkEdit struct{ file, from, to string }

// checkWithEdit runs scripts/check-environments on a copy of the stacks with
// the edits made, in order, all of one file, and requires that it fails with
// exit code 1.
func checkWithEdit(t *testing.T, edits ...networkEdit) string {
	t.Helper()
	missing := ""
	out, err := runCheckEnvironmentsOnCopy(t, edits[0].file, func(body string) string {
		for _, edit := range edits {
			switch {
			case edit.from == "":
				body += edit.to
			case strings.Count(body, edit.from) != 1:
				missing = edit.from
			default:
				body = strings.Replace(body, edit.from, edit.to, 1)
			}
		}
		return body
	})
	if missing != "" {
		t.Fatalf("%s does not hold %q once", edits[0].file, missing)
	}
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
	cases := []struct {
		name, service string
		edits         []networkEdit
	}{
		{"Postgres on one too many", "postgres", []networkEdit{{"postgres.yaml", only, "    networks: [default, poller]\n"}}},
		{"Postgres on a wrong one", "postgres", []networkEdit{{"postgres.yaml", only, "    networks: [edge]\n"}}},
		{"Postgres naming none", "postgres", []networkEdit{{"postgres.yaml", only, ""}}},
		{"the backend on one too many", "backend", []networkEdit{{"stack.yaml", backend, "    networks: [default, edge, poller]\n"}}},
		{"the backend on a wrong one", "backend", []networkEdit{{"stack.yaml", backend, "    networks: [default, poller]\n"}}},
		{"the backend on one too few", "backend", []networkEdit{{"stack.yaml", backend, only}}},
		{"the backend naming none", "backend", []networkEdit{{"stack.yaml", backend, ""}}},
		{"Caddy on the data network too", "caddy", []networkEdit{{"stack.yaml", caddy, "    networks: [default, edge, grafana]\n"}}},
		{"Caddy on a wrong one", "caddy", []networkEdit{{"stack.yaml", caddy, "    networks: [default, grafana]\n"}}},
		{"Caddy naming none", "caddy", []networkEdit{{"stack.yaml", caddy, ""}}},
		{"the poller on one too many", "poller", []networkEdit{{"stack.yaml", poller, "    networks: [default, poller]\n"}}},
		{"the poller on a wrong one", "poller", []networkEdit{{"stack.yaml", poller, "    networks: [edge]\n"}}},
		{"the poller naming none", "poller", []networkEdit{{"stack.yaml", poller, ""}}},
		{"the fake provider on one too many", "fakeidp", []networkEdit{{"stack.local.yaml", fakeEdge, fakeEdge + "      default:\n"}}},
		{"the fake provider on a wrong one", "fakeidp", []networkEdit{{"stack.local.yaml", fakeEdge, "      default:\n        aliases: [fakeidp.localhost]\n"}}},
		{"the fake provider naming none", "fakeidp", []networkEdit{{"stack.local.yaml", "    networks:\n      # The backends reach it here.\n" + fakeEdge + fakeGrafana, ""}}},

		{"the local backend on one more", "backend", []networkEdit{{"stack.local.yaml", "  backend:\n", "  backend:\n    networks: [poller]\n"}}},
		{"the local Caddy on one more", "caddy", []networkEdit{{"stack.local.yaml", "  caddy:\n", "  caddy:\n    networks: [default]\n"}}},
		{"the local poller on one more", "poller", []networkEdit{{"stack.local.yaml", "  fakeidp:\n", "  poller:\n    networks: [default]\n  fakeidp:\n"}}},
		{"the public backend on one more", "backend", []networkEdit{{"stack.public.yaml", "  backend:\n", "  backend:\n    networks: [poller]\n"}}},
		{"the public Caddy on one more", "caddy", []networkEdit{{"stack.public.yaml", "  caddy:\n", "  caddy:\n    networks: [default]\n"}}},
		{"the public poller on one more", "poller", []networkEdit{{"stack.public.yaml", "  poller:\n", "  poller:\n    networks: [default]\n"}}},

		{"the migration on one too many", "migrate", []networkEdit{
			{"migrate.yaml", only, "    networks: [default, other]\n"},
		}},
		{"the migration on a wrong one", "migrate", []networkEdit{
			{"migrate.yaml", only, "    networks: [other]\n"},
		}},
		{"the migration naming none", "migrate", []networkEdit{{"migrate.yaml", only, ""}}},
		{"the local migration on one more", "migrate", []networkEdit{
			{"migrate.local.yaml", "  migrate:\n", "  migrate:\n    networks: [other]\n"},
			{"migrate.local.yaml", "", "\nnetworks:\n  other:\n    name: ${STACK:?}_edge\n    external: true\n"},
		}},
		{"the publish step on one too many", "publish", []networkEdit{{"publish.yaml", only, "    networks: [default, other]\n"}}},
		{"the publish step on a wrong one", "publish", []networkEdit{{"publish.yaml", only, "    networks: [other]\n"}}},
		{"the publish step naming none", "publish", []networkEdit{{"publish.yaml", only, ""}}},
	}
	// The network "other" must be declared for the stack to render.
	declare := map[string]networkEdit{
		"migrate.yaml": {"migrate.yaml", migrateDeclared, migrateOther},
		"publish.yaml": {"publish.yaml", publishDeclared, publishOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			edits := c.edits
			if d, ok := declare[edits[0].file]; ok && strings.Contains(edits[0].to, "other") {
				edits = append(edits, d)
			}
			out := checkWithEdit(t, edits...)
			named := regexp.MustCompile(`(?m)^check-environments: .*\b` + c.service + `\b.*network`)
			if !named.MatchString(out) {
				t.Errorf("check-environments said\n%s\nwant it to name %s over its networks", out, c.service)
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
