//go:build staging

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const (
	postgresService = "nommie-local_postgres"
	caddyService    = "nommie-local_caddy"
)

// Local staging's four credentials, which scripts/staging makes. They are
// throwaway values committed with it. A deploy must put none of them where
// docker inspect shows it.
var localCredentials = map[string]string{
	"the owner's password":     "nommie-local",
	"the restricted password":  "nommie-local-app",
	"the client secret":        "nommie-local-secret",
	"the Cloudflare API token": strings.Repeat("a", 40),
}

// containersOf returns the ids of every container, running or not, of a
// service.
func containersOf(t *testing.T, service string) []string {
	t.Helper()
	out := mustDocker(t, "ps", "-a", "-q", "--no-trunc", "--filter", "label=com.docker.swarm.service.name="+service)
	ids := strings.Fields(out)
	if len(ids) == 0 {
		t.Fatalf("no container of %s", service)
	}
	return ids
}

func runningContainer(t *testing.T, service string) string {
	t.Helper()
	out := mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "status=running",
		"--filter", "label=com.docker.swarm.service.name="+service)
	ids := strings.Fields(out)
	if len(ids) == 0 {
		t.Fatalf("no running container of %s", service)
	}
	return ids[0]
}

// collectStrings adds every string in a decoded JSON value, except under the
// key Labels, where Swarm writes the stack's name, which is also a
// credential's value in local staging.
func collectStrings(v any, into *[]string) {
	switch v := v.(type) {
	case string:
		*into = append(*into, v)
	case []any:
		for _, e := range v {
			collectStrings(e, into)
		}
	case map[string]any:
		for k, e := range v {
			if k == "Labels" {
				continue
			}
			collectStrings(e, into)
		}
	}
}

func TestNoContainerShowsACredential(t *testing.T) {
	for _, service := range []string{backendService, postgresService, caddyService, migrateService} {
		for _, id := range containersOf(t, service) {
			var inspected []any
			if err := json.Unmarshal([]byte(mustDocker(t, "inspect", "--type", "container", id)), &inspected); err != nil {
				t.Fatalf("reading the inspection of a container of %s: %v", service, err)
			}
			var all []string
			collectStrings(inspected, &all)
			for what, value := range localCredentials {
				for _, s := range all {
					// A whole string, or the end of an NAME=value entry. Of
					// the values that are not a prefix of the stack's names,
					// any appearance counts.
					shown := s == value || strings.HasSuffix(s, "="+value)
					if value != "nommie-local" {
						shown = strings.Contains(s, value)
					}
					// Local staging's client id, which is no credential, is
					// the same word as the owner's password.
					if strings.HasPrefix(s, "GOOGLE_CLIENT_ID=") {
						shown = false
					}
					if shown {
						t.Errorf("docker inspect of a container of %s shows %s in %q", service, what, s)
					}
				}
			}
		}
	}
}

// A public environment's Caddyfile needs both, and local staging's neither.
func TestCaddyHoldsItsModules(t *testing.T) {
	modules := strings.Fields(mustDocker(t, "exec", runningContainer(t, caddyService), "caddy", "list-modules"))
	for _, want := range []string{"dns.providers.cloudflare", "dynamic_dns"} {
		if !slices.Contains(modules, want) {
			t.Errorf("caddy list-modules lacks %s", want)
		}
	}
}

func TestBackendsConnectAsTheRestrictedRole(t *testing.T) {
	requireTwoBackends(t)
	s := sharedSession(t)
	// Calls that need the database, enough to reach both backends.
	for range 20 {
		if status, _, _, err := getMe(t.Context(), s.client); err != nil || status != 200 {
			t.Fatalf("GetMe: status %d, %v", status, err)
		}
	}
	pg := runningContainer(t, postgresService)
	const query = "SELECT usename FROM pg_stat_activity " +
		"WHERE datname = 'nommie' AND backend_type = 'client backend' AND pid <> pg_backend_pid()"
	out := mustDocker(t, "exec", pg, "psql", "--username", "nommie", "--dbname", "nommie", "--no-psqlrc", "--tuples-only", "--no-align", "--command", query)
	users := strings.Fields(out)
	if len(users) == 0 {
		t.Fatal("the database has no session other than this query's")
	}
	for _, user := range users {
		if user != "nommie_app" {
			t.Errorf("a session belongs to %q, want nommie_app", user)
		}
	}
}
