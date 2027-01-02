package status_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/status"
)

// publicStack passes values as deploy/stack.public.yaml does.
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
`

const (
	at     = "2027-03-01T10:20:30Z"
	emails = "SITE_ALLOWED_EMAILS"
)

// base is a deployed public environment whose services run what is stored.
func base() status.Facts {
	return status.Facts{
		Environment: "staging",
		Backend: status.Is(docker.Service{
			Image: "reg.example/owner/nommie-backend:run0", Labels: map[string]string{"nommie.started-by": "automatic"}, Replicas: new(2),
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
			"SITE_BACKENDS": "2", "SITE_DEPLOYS": "manual", "SITE_ACCEPTS": "releases", "SITE_POLL_INTERVAL": "300",
		}),
		Names: []string{
			"SITE_HOST", "SITE_DNS_RECORD", "SITE_DNS_ZONE", "SITE_CLIENT_ID", "SITE_ADMIN_EMAIL", emails,
			"SITE_BACKENDS", "SITE_DEPLOYS", "SITE_ACCEPTS", "SITE_POLL_INTERVAL",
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

// wanted is the base's lines with these put for the lines of the same names.
func wanted(t *testing.T, changed []string) []string {
	t.Helper()
	lines := slices.Clone(baseLines)
	for _, c := range changed {
		name, _, _ := strings.Cut(c, ": ")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, name+": ") })
		if i < 0 {
			t.Fatalf("no line of %q", name)
		}
		lines[i] = c
	}
	return lines
}

type change = func(*status.Facts)

func labels(l map[string]string) change {
	return func(f *status.Facts) { f.Backend.Value.Labels = l }
}

// automatic is a record of an automatic deploy of v2027.2.1, and the container
// of one of version.
func automatic(container string, exit int, version string) change {
	return func(f *status.Facts) {
		f.LastAutomatic = status.Is(environment.Deployed{At: at, Version: "v2027.2.1"})
		f.AutomaticContainer = status.Is(docker.Container{
			Status: container, ExitCode: exit, Labels: map[string]string{"nommie.automatic-deploy": version},
		})
	}
}

// allowlist is what the backend runs and what is stored.
func allowlist(effect, stored string) change {
	return func(f *status.Facts) {
		f.Stored.Value[emails] = stored
		f.Env["backend"] = status.Is([]string{
			"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=client",
			"ALLOWED_EMAILS=" + effect, "ADMIN_EMAIL=root@example.com",
		})
	}
}

// Each kind of line, and the states an operator acts on. The whole output of
// the program is tested in internal/deployscripts.
func TestStatusLinesFromFacts(t *testing.T) {
	t.Parallel()
	const last = "last automatic: v2027.2.1 at " + at
	for _, row := range []struct {
		name   string
		change change
		want   []string
		failed bool
	}{
		{name: "everything applied", change: func(*status.Facts) {}},
		{name: "not deployed", change: func(f *status.Facts) {
			f.Backend = status.Answer[docker.Service]{State: status.None}
			f.Env["backend"] = status.Answer[[]string]{State: status.None}
		}, want: []string{"running: nothing", "version: -", "schema: -", "held: -", "registry: -", "backends: -"}},
		{name: "held by a person", change: labels(map[string]string{"nommie.started-by": "manual", "nommie.version": "v2027.3.1"}),
			want: []string{"version: v2027.3.1", "held: yes"}},
		{name: "held by the poller", change: labels(map[string]string{"nommie.started-by": "manual", "nommie.held-for": "v2027.4.1 needs: x"}),
			want: []string{"held: yes, v2027.4.1 needs: x"}},
		{name: "the poller wanted and not running", change: func(f *status.Facts) { f.Poller = status.Is(docker.Replicas{Wanted: 1}) },
			want: []string{"polling: not running"}},
		{name: "secrets missing", change: func(f *status.Facts) { f.MissingSecrets = status.Is([]string{"a", "b"}) },
			want: []string{"secrets: missing a, b"}},

		{name: "an automatic deploy that succeeded", change: automatic("exited", 0, "v2027.2.1"), want: []string{last, "last automatic result: succeeded"}},
		{name: "one that failed", change: automatic("exited", 3, "v2027.2.1"), want: []string{last, "last automatic result: failed, exit 3"}, failed: true},
		{name: "a container of another version", change: automatic("exited", 0, "v2027.1.1"), want: []string{last, "last automatic result: unknown"}},

		{name: "values that differ, and one the service lacks", change: func(f *status.Facts) {
			f.Env["poller"] = status.Is([]string{"ACCEPTS=candidates", "DEPLOYS=manual"})
			f.Backend.Value.Replicas = new(1)
		}, want: []string{"backends: 1", "SITE_BACKENDS: 1 -> 2", "SITE_ACCEPTS: candidates -> releases", "SITE_POLL_INTERVAL: unset -> 300"}},
		{name: "a service that cannot be read", change: func(f *status.Facts) { f.Env["poller"] = status.Answer[[]string]{} },
			want: []string{"SITE_DEPLOYS: unknown -> manual", "SITE_ACCEPTS: unknown -> releases", "SITE_POLL_INTERVAL: unknown -> 300"}},

		// The list is personal data: a count, whatever the backend runs.
		{name: "emails the service lacks", change: func(f *status.Facts) {
			f.Env["backend"] = status.Is([]string{
				"PUBLIC_URL=https://play.example.com", "GOOGLE_CLIENT_ID=client", "ADMIN_EMAIL=root@example.com",
			})
		}, want: []string{emails + ": unset -> 2 entries"}},
		{name: "emails added and removed", change: allowlist("a@x.com,b@x.com", "b@x.com,c@x.com,d@x.com"),
			want: []string{emails + ": 2 entries -> 3, adds c@x.com, d@x.com, removes a@x.com"}},
		{name: "emails, all removed", change: allowlist("a@x.com", " , "),
			want: []string{emails + ": 1 entry -> empty, anyone may sign up, removes a@x.com"}},
		{name: "emails, case and spaces alone", change: allowlist("a@x.com,b@x.com", "B@x.com, a@x.com"),
			want: []string{emails + ": 2 entries -> 2, same entries"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			facts := base()
			row.change(&facts)
			lines, failed := facts.Lines()
			if want := wanted(t, row.want); !slices.Equal(lines, want) {
				t.Errorf("lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
			}
			if failed != row.failed {
				t.Errorf("failed %v; want %v", failed, row.failed)
			}
		})
	}
}
