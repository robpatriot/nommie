package status_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/status"
)

// publicStack passes values as deploy/stack.public.yaml does; the worker adds
// one with text on both sides.
const publicStack = `services:
  backend:
    environment:
      PUBLIC_URL: https://${SITE_HOST:?}
      OIDC_ISSUER_URL: https://accounts.google.com
      GOOGLE_CLIENT_ID: ${SITE_CLIENT_ID:?}
      ALLOWED_EMAILS: ${SITE_ALLOWED_EMAILS?}
      ADMIN_EMAIL: ${SITE_ADMIN_EMAIL:?}
  caddy:
    environment:
      SITE_ADDRESS: https://${SITE_HOST:?}
  poller:
    environment:
      ACCEPTS: ${SITE_ACCEPTS:?}
      POLL_INTERVAL: ${SITE_POLL_INTERVAL:?}
      DEPLOYS: ${SITE_DEPLOYS:?}
  worker:
    environment:
      COLOUR: pre-${SITE_COLOUR:?}-post
`

const (
	image  = "reg.example/owner/nommie-backend:run0"
	at     = "2027-03-01T10:20:30Z"
	anyone = "empty, anyone may sign up"

	backendName = "SITE_BACKENDS"
	emails      = "SITE_ALLOWED_EMAILS"
)

func ptr(n int) *int { return &n }

// base is a deployed public environment whose services run what is stored.
func base() status.Facts {
	return status.Facts{
		Environment: "staging",
		Backend: status.Is(docker.Service{
			Image: image, Labels: map[string]string{"nommie.started-by": "automatic"}, Replicas: ptr(2),
		}),
		Schema:             status.Answer[schema.Record]{State: status.None},
		Poller:             status.Is(docker.Replicas{Running: 1, Wanted: 1}),
		MissingSecrets:     status.Is([]string{}),
		LastDeployed:       status.Answer[environment.Deployed]{State: status.None},
		LastAutomatic:      status.Answer[environment.Deployed]{State: status.None},
		AutomaticContainer: status.Answer[docker.Container]{State: status.None},
		Highest:            status.Is("v2027.3.1"),
		Stored: status.Is(map[string]string{
			"SITE_HOST": "play.example.com", "SITE_DNS_RECORD": "dynamic", "SITE_DNS_ZONE": "example.com",
			"SITE_CLIENT_ID": "client", "SITE_ADMIN_EMAIL": "root@example.com", emails: "a@x.com,b@x.com",
			backendName: "2", "SITE_DEPLOYS": "manual", "SITE_ACCEPTS": "releases", "SITE_POLL_INTERVAL": "300",
		}),
		Names: []string{
			"SITE_HOST", "SITE_DNS_RECORD", "SITE_DNS_ZONE", "SITE_CLIENT_ID", "SITE_ADMIN_EMAIL", emails,
			backendName, "SITE_DEPLOYS", "SITE_ACCEPTS", "SITE_POLL_INTERVAL", "SITE_UNUSED", "SITE_COLOUR",
		},
		Settings: stack.Settings(publicStack),
		Env: map[string]status.Answer[[]string]{
			"backend": status.Is([]string{
				"PUBLIC_URL=https://play.example.com", "OIDC_ISSUER_URL=https://accounts.google.com",
				"GOOGLE_CLIENT_ID=client", "ALLOWED_EMAILS=a@x.com,b@x.com", "ADMIN_EMAIL=root@example.com",
			}),
			"caddy":  status.Is([]string{"SITE_ADDRESS=https://play.example.com"}),
			"poller": status.Is([]string{"ACCEPTS=releases", "DEPLOYS=manual", "POLL_INTERVAL=300"}),
		},
	}
}

var baseLines = []string{
	"environment: staging", "running: run0", "version: unknown", "last deployed: none", "schema: none",
	"held: no", "polling: on", "highest: v2027.3.1", "last automatic: none", "last automatic result: -",
	"registry: reg.example/owner", "backends: 2", "secrets: all present", "values: stored",
	"SITE_HOST: play.example.com", "SITE_DNS_RECORD: dynamic", "SITE_DNS_ZONE: example.com",
	"SITE_CLIENT_ID: client", "SITE_ADMIN_EMAIL: root@example.com", "SITE_ALLOWED_EMAILS: 2 entries",
	"SITE_BACKENDS: 2", "SITE_DEPLOYS: manual", "SITE_ACCEPTS: releases", "SITE_POLL_INTERVAL: 300",
}

// wanted is the base's lines with these put for the lines of the same names,
// and any other added at the end.
func wanted(changed []string, noSite bool) []string {
	lines := slices.Clone(baseLines)
	if noSite {
		lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "SITE_") })
	}
	for _, c := range changed {
		name, _, _ := strings.Cut(c, ": ")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, name+": ") })
		if i < 0 {
			lines = append(lines, c)
		} else {
			lines[i] = c
		}
	}
	return lines
}

type change = func(*status.Facts)

func all(changes ...change) change {
	return func(f *status.Facts) {
		for _, c := range changes {
			c(f)
		}
	}
}

func service(edit func(*docker.Service)) change {
	return func(f *status.Facts) {
		s := f.Backend.Value
		s.Labels = maps.Clone(s.Labels)
		edit(&s)
		f.Backend = status.Is(s)
	}
}

func labels(pairs ...string) change {
	return service(func(s *docker.Service) {
		s.Labels = map[string]string{}
		for _, p := range pairs {
			k, v, _ := strings.Cut(p, "=")
			s.Labels[k] = v
		}
	})
}

func replicas(n int) change { return service(func(s *docker.Service) { s.Replicas = ptr(n) }) }

func env(name string, settings ...string) change {
	return func(f *status.Facts) { f.Env[name] = status.Is(settings) }
}

func envState(state status.State, names ...string) change {
	return func(f *status.Facts) {
		for _, n := range names {
			f.Env[n] = status.Answer[[]string]{State: state}
		}
	}
}

func store(name, value string) change {
	return func(f *status.Facts) {
		m := maps.Clone(f.Stored.Value)
		m[name] = value
		f.Stored = status.Is(m)
	}
}

func backendGone(f *status.Facts) {
	f.Backend = status.Answer[docker.Service]{State: status.None}
	envState(status.None, "backend")(f)
}

func backendUnknown(f *status.Facts) {
	f.Backend = status.Answer[docker.Service]{}
	envState(status.Unknown, "backend")(f)
}

func secrets(names ...string) change {
	return func(f *status.Facts) { f.MissingSecrets = status.Is(names) }
}

func lastDeployed(version, tag string) change {
	return func(f *status.Facts) {
		f.LastDeployed = status.Is(environment.Deployed{At: at, Version: version, Tag: tag})
	}
}

func record(t *testing.T, line string) change {
	t.Helper()
	r, ok := schema.ParseRecord(line)
	if !ok {
		t.Fatalf("not a record: %q", line)
	}
	return func(f *status.Facts) { f.Schema = status.Is(r) }
}

func automatic(version string) change {
	return func(f *status.Facts) { f.LastAutomatic = status.Is(environment.Deployed{At: at, Version: version}) }
}

func ran(containerStatus string, exit int, version string) change {
	return func(f *status.Facts) {
		f.AutomaticContainer = status.Is(docker.Container{
			Status: containerStatus, ExitCode: exit, Labels: map[string]string{"nommie.automatic-deploy": version},
		})
	}
}

// allowlist is what is stored and what the backend runs.
func allowlist(effect, stored string) change {
	return all(store(emails, stored), env("backend",
		"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=client",
		"ALLOWED_EMAILS="+effect, "ADMIN_EMAIL=root@example.com"))
}

func TestStatusLinesFromFacts(t *testing.T) {
	t.Parallel()
	numbered := func(n int) string {
		var out []string
		for i := 1; i <= n; i++ {
			out = append(out, "e"+strconv.Itoa(i)+"@x.com")
		}
		return strings.Join(out, ",")
	}
	// The values the backend holds, when it cannot be read.
	unreadBackendRows := []string{
		"SITE_HOST: unknown -> play.example.com", "SITE_CLIENT_ID: unknown -> client",
		"SITE_ADMIN_EMAIL: unknown -> root@example.com", "SITE_ALLOWED_EMAILS: unknown -> 2 entries",
		"SITE_BACKENDS: unknown -> 2",
	}
	oneReplica := []string{"backends: 1", "SITE_BACKENDS: 1 -> 2"}
	with := func(first []string, more ...string) []string { return append(slices.Clone(first), more...) }

	rows := []struct {
		name   string
		change change
		want   []string
		noSite bool
	}{
		{name: "everything applied", change: all()},

		{name: "the image has a digest", change: all(service(func(s *docker.Service) {
			s.Image = image + "@sha256:" + strings.Repeat("a", 64)
		}), replicas(1)), want: oneReplica},
		{name: "built on the host", change: service(func(s *docker.Service) { s.Image = "nommie-backend:run0" }),
			want: []string{"registry: none"}},
		{name: "no replicas wanted", change: replicas(0), want: []string{"backends: 0", "SITE_BACKENDS: 0 -> 2"}},
		{name: "not deployed", change: backendGone, want: []string{
			"running: nothing", "version: -", "schema: -", "held: -", "registry: -", "backends: -",
		}},
		{name: "the backend cannot be inspected", change: backendUnknown,
			want: with(unreadBackendRows, "running: unknown", "version: unknown", "held: unknown", "registry: unknown", "backends: unknown")},
		{name: "services cannot be listed", change: all(backendUnknown, func(f *status.Facts) {
			f.Schema = status.Answer[schema.Record]{}
			f.Poller = status.Answer[docker.Replicas]{}
		}, envState(status.Unknown, "caddy", "poller")),
			want: with(unreadBackendRows, "running: unknown", "version: unknown", "schema: unknown", "held: unknown",
				"polling: unknown", "registry: unknown", "backends: unknown", "SITE_DEPLOYS: unknown -> manual",
				"SITE_ACCEPTS: unknown -> releases", "SITE_POLL_INTERVAL: unknown -> 300")},

		{name: "held by a person", change: labels("nommie.started-by=manual"), want: []string{"held: yes"}},
		{name: "held, with no label", change: labels(), want: []string{"held: yes"}},
		{name: "held by the poller", change: labels("nommie.started-by=manual", "nommie.held-for=v2027.4.1 needs: the secret x is missing"),
			want: []string{"held: yes, v2027.4.1 needs: the secret x is missing"}},
		{name: "a version label", change: labels("nommie.started-by=automatic", "nommie.version=v2027.3.1"), want: []string{"version: v2027.3.1"}},
		{name: "the label of a candidate", change: labels("nommie.started-by=automatic", "nommie.version=v2027.3.2-rc.1"), want: []string{"version: v2027.3.2-rc.1"}},
		{name: "the version label is none", change: labels("nommie.started-by=automatic", "nommie.version=none"), want: []string{"version: none"}},
		{name: "the version label is unknown", change: labels("nommie.started-by=automatic", "nommie.version=unknown"), want: []string{"version: unknown"}},
		{name: "a version label and a hold", change: labels("nommie.started-by=manual", "nommie.version=v2027.3.1"), want: []string{"version: v2027.3.1", "held: yes"}},
		{name: "a version label and no started-by", change: labels("nommie.version=v2027.3.1"), want: []string{"version: v2027.3.1", "held: yes"}},

		{name: "poller wants none", change: func(f *status.Facts) { f.Poller = status.Is(docker.Replicas{}) }, want: []string{"polling: off"}},
		{name: "no poller service", change: func(f *status.Facts) { f.Poller = status.Answer[docker.Replicas]{State: status.None} }, want: []string{"polling: off"}},
		{name: "poller wanted and not running", change: func(f *status.Facts) { f.Poller = status.Is(docker.Replicas{Wanted: 1}) }, want: []string{"polling: not running"}},

		{name: "candidates accepted", change: all(store("SITE_ACCEPTS", "candidates"),
			env("poller", "ACCEPTS=candidates", "DEPLOYS=manual", "POLL_INTERVAL=300"),
			func(f *status.Facts) { f.Highest = status.Is("v2027.3.2-rc.1") }),
			want: []string{"highest: v2027.3.2-rc.1", "SITE_ACCEPTS: candidates"}},
		{name: "the registry's list cannot be read", change: func(f *status.Facts) { f.Highest = status.Answer[string]{} }, want: []string{"highest: unknown"}},
		{name: "no version accepted", change: func(f *status.Facts) { f.Highest = status.Answer[string]{State: status.None} }, want: []string{"highest: none"}},
		{name: "no values stored", change: func(f *status.Facts) {
			f.Stored = status.Answer[map[string]string]{State: status.None}
			f.Highest = status.Answer[string]{}
		}, want: []string{"highest: unknown", "values: none stored"}, noSite: true},
		{name: "the stored values cannot be read", change: func(f *status.Facts) {
			f.Stored = status.Answer[map[string]string]{}
			f.Highest = status.Answer[string]{}
		}, want: []string{"highest: unknown", "values: unknown"}, noSite: true},

		{name: "every secret missing", change: secrets("database_owner_password", "database_password", "google_client_secret", "cloudflare_api_token"),
			want: []string{"secrets: missing database_owner_password, database_password, google_client_secret, cloudflare_api_token"}},
		{name: "some secrets missing, in their order", change: secrets("database_owner_password", "cloudflare_api_token"),
			want: []string{"secrets: missing database_owner_password, cloudflare_api_token"}},
		{name: "the secrets cannot be listed", change: func(f *status.Facts) { f.MissingSecrets = status.Answer[[]string]{} },
			want: []string{"secrets: unknown"}},

		{name: "a record of the last deploy", change: lastDeployed("v2027.3.1", "abc123"), want: []string{"last deployed: v2027.3.1 (abc123) at " + at}},
		{name: "last deployed no version", change: lastDeployed("none", "abc123"), want: []string{"last deployed: none (abc123) at " + at}},
		{name: "last deployed an unknown version", change: lastDeployed("unknown", "abc123"), want: []string{"last deployed: unknown (abc123) at " + at}},
		{name: "the last deploy cannot be read", change: func(f *status.Facts) { f.LastDeployed = status.Answer[environment.Deployed]{} },
			want: []string{"last deployed: unknown"}},
		{name: "last deployed, the site down", change: all(lastDeployed("v2027.3.1", "abc123"), backendGone), want: []string{
			"running: nothing", "version: -", "schema: -", "held: -", "registry: -", "backends: -",
			"last deployed: v2027.3.1 (abc123) at " + at,
		}},
		{name: "last deployed and a version label that differ", change: all(lastDeployed("v2027.3.1", "abc123"),
			labels("nommie.started-by=automatic", "nommie.version=v2027.2.1")),
			want: []string{"version: v2027.2.1", "last deployed: v2027.3.1 (abc123) at " + at}},

		{name: "schema back to a version", change: record(t, "abc123 1767312000 1767225600 v2027.2.1 removal no"),
			want: []string{"schema: abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z)"}},
		{name: "schema back to a version, as held", change: record(t, "abc123 1767312000 1767225600 v2027.2.1 limit yes"),
			want: []string{"schema: abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z) (tags as held)"}},
		{name: "schema back to a version, over a first migration", change: record(t, "abc123 1767312000 1767225600 v2027.2.1 first-migration no"),
			want: []string{"schema: abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z)"}},
		{name: "schema serves every version", change: record(t, "abc123 1767312000 0 all history no"),
			want: []string{"schema: abc123 serves every earlier version"}},
		{name: "schema serves every version, as held", change: record(t, "abc123-dirty-20270101 1767312000 0 all history yes"),
			want: []string{"schema: abc123-dirty-20270101 serves every earlier version (tags as held)"}},
		{name: "schema serves no version", change: record(t, "abc123 1767312000 1767312000 none first-migration no"),
			want: []string{"schema: abc123 serves no earlier version"}},
		{name: "schema serves no version, as held", change: record(t, "abc123 1767312000 1767312000 none removal yes"),
			want: []string{"schema: abc123 serves no earlier version (tags as held)"}},
		{name: "the schema record cannot be read", change: func(f *status.Facts) { f.Schema = status.Answer[schema.Record]{} },
			want: []string{"schema: unknown"}},

		{name: "an automatic deploy running", change: all(automatic("v2027.2.1"), ran("running", 0, "v2027.2.1")),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: running"}},
		{name: "succeeded", change: all(automatic("v2027.2.1"), ran("exited", 0, "v2027.2.1")),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: succeeded"}},
		{name: "failed", change: all(automatic("v2027.2.1"), ran("exited", 3, "v2027.2.1")),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: failed, exit 3"}},
		{name: "never started", change: all(automatic("v2027.2.1"), ran("created", 0, "v2027.2.1")),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: not started"}},
		{name: "no container", change: automatic("v2027.2.1"),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: unknown"}},
		{name: "a container of another version", change: all(automatic("v2027.3.1"), ran("exited", 0, "v2027.2.1")),
			want: []string{"last automatic: v2027.3.1 at " + at, "last automatic result: unknown"}},
		{name: "a container and no record", change: ran("exited", 0, "v2027.2.1")},
		{name: "the automatic record cannot be read", change: func(f *status.Facts) { f.LastAutomatic = status.Answer[environment.Deployed]{} },
			want: []string{"last automatic: unknown", "last automatic result: unknown"}},
		{name: "the container cannot be read", change: all(automatic("v2027.2.1"), func(f *status.Facts) { f.AutomaticContainer = status.Answer[docker.Container]{} }),
			want: []string{"last automatic: v2027.2.1 at " + at, "last automatic result: unknown"}},

		{name: "local", change: func(f *status.Facts) {
			f.Environment = "local"
			labels("nommie.started-by=manual", "nommie.version=v2027.3.1")(f)
			service(func(s *docker.Service) { s.Image = "nommie-backend:run0" })(f)
			replicas(1)(f)
			f.Poller = status.Is(docker.Replicas{})
		}, want: []string{"environment: local", "version: v2027.3.1", "held: yes", "polling: off", "highest: -", "registry: none", "backends: 1", "values: -"}, noSite: true},
		{name: "local, with a schema, a record and secrets missing", change: all(
			func(f *status.Facts) { f.Environment = "local" },
			record(t, "abc123 1767312000 0 all history no"), lastDeployed("v2027.3.1", "abc123"), secrets("database_password")),
			want: []string{"environment: local", "highest: -", "values: -", "schema: abc123 serves every earlier version",
				"last deployed: v2027.3.1 (abc123) at " + at, "secrets: missing database_password"}, noSite: true},

		{name: "the host differs", change: env("backend", "PUBLIC_URL=https://old.example.com", "GOOGLE_CLIENT_ID=client",
			"ALLOWED_EMAILS=a@x.com,b@x.com", "ADMIN_EMAIL=root@example.com"),
			want: []string{"SITE_HOST: old.example.com -> play.example.com"}},
		{name: "the first service holding the host is read", change: env("caddy", "SITE_ADDRESS=https://other.example.com")},
		{name: "the client differs", change: env("backend", "PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=old-client",
			"ALLOWED_EMAILS=a@x.com,b@x.com", "ADMIN_EMAIL=root@example.com"),
			want: []string{"SITE_CLIENT_ID: old-client -> client"}},
		{name: "the poller's settings differ", change: env("poller", "ACCEPTS=candidates", "DEPLOYS=poll", "POLL_INTERVAL=60"),
			want: []string{"SITE_ACCEPTS: candidates -> releases", "SITE_DEPLOYS: poll -> manual", "SITE_POLL_INTERVAL: 60 -> 300"}},
		{name: "a setting the service lacks", change: env("poller", "ACCEPTS=releases", "DEPLOYS=manual"),
			want: []string{"SITE_POLL_INTERVAL: unset -> 300"}},
		{name: "a service with no settings", change: env("backend"), want: []string{
			"SITE_HOST: unset -> play.example.com", "SITE_CLIENT_ID: unset -> client",
			"SITE_ADMIN_EMAIL: unset -> root@example.com", "SITE_ALLOWED_EMAILS: unset -> 2 entries",
		}},
		{name: "no service holds them", change: envState(status.None, "backend", "poller", "caddy")},
		{name: "the first service of the host is gone, the second runs another", change: all(
			envState(status.None, "backend"), env("caddy", "SITE_ADDRESS=https://other.example.com"))},
		{name: "a value holding =, the same", change: all(store("SITE_CLIENT_ID", "a=b=="), env("backend",
			"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=a=b==", "ALLOWED_EMAILS=a@x.com,b@x.com", "ADMIN_EMAIL=root@example.com")),
			want: []string{"SITE_CLIENT_ID: a=b=="}},
		{name: "a value holding =, different", change: all(store("SITE_CLIENT_ID", "a=b=="), env("backend",
			"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=a=c==", "ALLOWED_EMAILS=a@x.com,b@x.com", "ADMIN_EMAIL=root@example.com")),
			want: []string{"SITE_CLIENT_ID: a=c== -> a=b=="}},
		{name: "DNS values reach no service", change: all(envState(status.Unknown, "caddy"),
			store("SITE_DNS_RECORD", "manual"), store("SITE_DNS_ZONE", "")),
			want: []string{"SITE_DNS_RECORD: manual", "SITE_DNS_ZONE: "}},
		{name: "a variable passed to no service", change: store("SITE_UNUSED", "anything"), want: []string{"SITE_UNUSED: anything"}},
		{name: "text around a value, the same", change: all(store("SITE_COLOUR", "red"), env("worker", "COLOUR=pre-red-post")),
			want: []string{"SITE_COLOUR: red"}},
		{name: "text around a value, different", change: all(store("SITE_COLOUR", "red"), env("worker", "COLOUR=pre-blue-post")),
			want: []string{"SITE_COLOUR: blue -> red"}},
		{name: "text around a value, unset", change: all(store("SITE_COLOUR", "red"), env("worker", "OTHER=1")),
			want: []string{"SITE_COLOUR: unset -> red"}},
		{name: "fewer backends run than stored", change: replicas(1), want: oneReplica},

		{name: "emails, one", change: allowlist("a@x.com", "a@x.com"), want: []string{"SITE_ALLOWED_EMAILS: 1 entry"}},
		{name: "emails, none", change: allowlist("", ""), want: []string{"SITE_ALLOWED_EMAILS: " + anyone}},
		{name: "emails, only spaces and commas", change: allowlist(" , ,", " , ,"), want: []string{"SITE_ALLOWED_EMAILS: " + anyone}},
		{name: "emails, duplicates by case", change: allowlist("a@x.com,A@x.com", "a@x.com,A@x.com"), want: []string{"SITE_ALLOWED_EMAILS: 1 entry"}},
		{name: "emails, a domain rule", change: allowlist("*@x.com,a@y.com", "*@x.com,a@y.com")},
		{name: "emails, one added", change: allowlist(numbered(14), numbered(14)+",new@example.com"),
			want: []string{"SITE_ALLOWED_EMAILS: 14 entries -> 15, adds new@example.com"}},
		{name: "emails, all removed", change: allowlist("a@example.com,b@example.com", ""),
			want: []string{"SITE_ALLOWED_EMAILS: 2 entries -> " + anyone + ", removes a@example.com, b@example.com"}},
		{name: "emails, all removed by spaces and commas", change: allowlist("a@example.com", " , "),
			want: []string{"SITE_ALLOWED_EMAILS: 1 entry -> " + anyone + ", removes a@example.com"}},
		{name: "emails, everyone gets a list", change: allowlist("", "a@x.com,b@x.com"),
			want: []string{"SITE_ALLOWED_EMAILS: " + anyone + " -> 2, adds a@x.com, b@x.com"}},
		{name: "emails added and removed", change: allowlist("a@x.com,b@x.com,c@x.com", "b@x.com,d@x.com,e@x.com"),
			want: []string{"SITE_ALLOWED_EMAILS: 3 entries -> 3, adds d@x.com, e@x.com, removes a@x.com, c@x.com"}},
		{name: "emails in the order of their own value", change: allowlist("q@x.com,p@x.com,b@x.com", "z@x.com,y@x.com,b@x.com"),
			want: []string{"SITE_ALLOWED_EMAILS: 3 entries -> 3, adds z@x.com, y@x.com, removes q@x.com, p@x.com"}},
		{name: "emails trimmed, lower case, once", change: allowlist("a@x.com", " N@X.com , n@x.com "),
			want: []string{"SITE_ALLOWED_EMAILS: 1 entry -> 1, adds n@x.com, removes a@x.com"}},
		{name: "emails, case alone", change: allowlist("a@x.com,b@x.com", "B@x.com, a@x.com"),
			want: []string{"SITE_ALLOWED_EMAILS: 2 entries -> 2, same entries"}},
		{name: "emails, spaces alone", change: allowlist("a@x.com", " a@x.com "), want: []string{"SITE_ALLOWED_EMAILS: 1 entry -> 1, same entries"}},
		{name: "emails, a duplicate alone", change: allowlist("a@x.com", "a@x.com,A@x.com"), want: []string{"SITE_ALLOWED_EMAILS: 1 entry -> 1, same entries"}},
		{name: "emails, none on either side as other text", change: allowlist(" ,", ""),
			want: []string{"SITE_ALLOWED_EMAILS: " + anyone + " -> " + anyone + ", same entries"}},
		{name: "emails in effect unset, one stored", change: all(store(emails, "a@x.com"), env("backend",
			"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=client", "ADMIN_EMAIL=root@example.com")),
			want: []string{"SITE_ALLOWED_EMAILS: unset -> 1 entry"}},
		{name: "emails in effect unset, none stored", change: all(store(emails, ""), env("backend",
			"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=client", "ADMIN_EMAIL=root@example.com")),
			want: []string{"SITE_ALLOWED_EMAILS: unset -> " + anyone}},
		{name: "emails in effect unknown, none stored", change: all(store(emails, ""), envState(status.Unknown, "backend")),
			want: []string{"SITE_HOST: unknown -> play.example.com", "SITE_CLIENT_ID: unknown -> client",
				"SITE_ADMIN_EMAIL: unknown -> root@example.com", "SITE_ALLOWED_EMAILS: unknown -> " + anyone}},
		{name: "emails stored when no service holds them", change: all(store(emails, "p@x.com,q@x.com"), envState(status.None, "backend"))},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			facts := base()
			row.change(&facts)
			lines, failed := facts.Lines()
			want := wanted(row.want, row.noSite)
			if !slices.Equal(lines, want) {
				t.Errorf("lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
			}
			if wantFailed := slices.Contains(want, "last automatic result: failed, exit 3"); failed != wantFailed {
				t.Errorf("failed %v; want %v", failed, wantFailed)
			}
		})
	}
}
