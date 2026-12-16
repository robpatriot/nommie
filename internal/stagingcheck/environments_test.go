//go:build staging

package stagingcheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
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

// Criterion 18.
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

// Criterion 19.
func TestCaddyRunsAsNobodyFromItsOwnImageWithItsModules(t *testing.T) {
	id := runningContainer(t, caddyService)
	image := strings.TrimSpace(mustDocker(t, "inspect", "--format", "{{.Config.Image}}", id))
	if !strings.HasPrefix(image, "nommie-caddy:") {
		t.Errorf("Caddy's image = %q, want nommie-caddy", image)
	}
	if uid := strings.TrimSpace(mustDocker(t, "exec", id, "id", "-u")); uid == "0" || uid == "" {
		t.Errorf("Caddy runs as user %q, want one other than root", uid)
	}
	modules := strings.Fields(mustDocker(t, "exec", id, "caddy", "list-modules"))
	for _, want := range []string{"dns.providers.cloudflare", "dynamic_dns"} {
		if !slices.Contains(modules, want) {
			t.Errorf("caddy list-modules lacks %s", want)
		}
	}
}

// Criterion 20.
func TestResponsesCarryNoAltSvc(t *testing.T) {
	for _, path := range []string{"/", "/games/1", "/assets/no-such-file-0123456789.js"} {
		resp, _ := getBody(t, path, nil)
		if got := resp.Header.Values("Alt-Svc"); len(got) != 0 {
			t.Errorf("GET %s carries Alt-Svc %q", path, got)
		}
	}
	if _, header, _, err := getMe(t.Context(), newClient(nil)); err != nil {
		t.Fatal(err)
	} else if got := header.Values("Alt-Svc"); len(got) != 0 {
		t.Errorf("GetMe carries Alt-Svc %q", got)
	}
}

// Criterion 21.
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

// Criterion 22.
func TestDeployWithANewImageTagLeavesCaddyAlone(t *testing.T) {
	original := backendTag(t)
	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	newTag := "caddycheck-" + suffix
	images := []string{"nommie-backend", "nommie-frontend", "nommie-fakeidp"}
	for _, image := range images {
		mustDocker(t, "tag", image+":"+original, image+":"+newTag)
	}
	t.Cleanup(func() {
		for _, image := range images {
			_, _ = docker(30*time.Second, "rmi", image+":"+newTag)
		}
	})
	t.Cleanup(func() {
		// Leaves the backends on the tag the test found.
		if out, _, err := deploy(t, 5*time.Minute, "IMAGE_TAG="+original); err != nil {
			t.Errorf("restoring deploy: %v\n%s", err, out)
		}
	})

	before := serviceTasks(t, caddyService)
	out, _, err := deploy(t, 5*time.Minute, "IMAGE_TAG="+newTag)
	if err != nil {

		t.Fatalf("deploy: %v\n%s", err, out)
	}
	if got := backendTag(t); got != newTag {
		t.Fatalf("the backend runs %q, want %q: the deploy did not use the new tag", got, newTag)
	}
	after := serviceTasks(t, caddyService)
	if !slices.Equal(before, after) {
		t.Errorf("Caddy's tasks changed:\nbefore %v\nafter  %v", before, after)
	}
}
