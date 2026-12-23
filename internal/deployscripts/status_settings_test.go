package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// realStatusStage is a status stage with the real stack files and the swarm
// holding every secret the real stack.yaml names.
func realStatusStage(t *testing.T) *pollStage {
	t.Helper()
	p := newStatusStage(t)
	p.useRealStacks()
	for _, name := range realSecrets {
		p.eng.addSecret("nommie-" + plEnv + "_" + name)
	}
	return p
}

// realSecrets are the secrets of deploy/stack.yaml, in its order.
var realSecrets = []string{"database_owner_password", "database_password", "google_client_secret", "cloudflare_api_token"}

func (p *pollStage) storeValues(body string) {
	p.tb.Helper()
	p.eng.addConfig(valuesConfig(plEnv), body)
}

// keepWithEnv keeps a service of the environment with this environment.
func (p *pollStage) keepWithEnv(short string, env ...string) {
	p.tb.Helper()
	if env == nil {
		env = []string{}
	}
	s := service{Replicas: 1, Running: 1, Env: env}
	if short == "backend" {
		s.Image = p.prefix + "nommie-backend:run0"
		s.Labels = []string{"nommie.started-by=automatic"}
		s.Replicas, s.Running = 2, 2
	}
	p.eng.setService("nommie-"+plEnv+"_"+short, s)
}

// applied makes the three services run the values the example stores.
func (p *pollStage) applied() {
	p.tb.Helper()
	v := exampleValues(p.tb)
	p.keepWithEnv("backend",
		"PUBLIC_URL=https://"+v["SITE_HOST"],
		"OIDC_ISSUER_URL=https://accounts.google.com",
		"GOOGLE_CLIENT_ID="+v["SITE_CLIENT_ID"],
		"ALLOWED_EMAILS="+v["SITE_ALLOWED_EMAILS"],
		"ADMIN_EMAIL="+v["SITE_ADMIN_EMAIL"])
	p.keepWithEnv("caddy",
		"SITE_ADDRESS=https://"+v["SITE_HOST"],
		"DNS_ZONE="+v["SITE_DNS_ZONE"],
		"DNS_LABEL="+v["SITE_DNS_LABEL"])
	p.keepWithEnv("poller", "ACCEPTS="+v["SITE_ACCEPTS"], "DEPLOYS="+v["SITE_DEPLOYS"], "POLL_INTERVAL="+v["SITE_POLL_INTERVAL"])
}

// rows reads the lines of status's output, as names in order and values.
func rows(t *testing.T, res result) ([]string, map[string]string) {
	t.Helper()
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	var names []string
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n") {
		name, value, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("line %q is not name: value", line)
		}
		names = append(names, name)
		values[name] = value
	}
	return names, values
}

func siteNames(t *testing.T, names []string) []string {
	t.Helper()
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, "SITE_") {
			out = append(out, n)
		}
	}
	return out
}

// Criterion 1: the rows, in order, with the SITE_ rows in the example's order
// and no accepts row.
func TestStatusRowOrder(t *testing.T) {
	t.Parallel()
	p := realStatusStage(t)
	p.applied()
	res := p.status()
	names, _ := rows(t, res)
	want := []string{
		"environment", "running", "version", "last deployed", "schema", "held", "polling", "highest", "last automatic", "last automatic result",
		"registry", "backends", "secrets", "values",
	}
	for _, v := range exampleVariables(t) {
		if strings.HasPrefix(v, "SITE_") {
			want = append(want, v)
		}
	}
	if !slices.Equal(names, want) {
		t.Errorf("rows %v; want %v", names, want)
	}
	p.wantOnlyLooked(t)
}

// Criterion 1: highest is unknown when the stored values cannot be read.
func TestStatusHighestWhenValuesCannotBeRead(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"config:ls", "config:inspect"} {
		t.Run(fail, func(t *testing.T) {
			p := realStatusStage(t)
			p.applied()
			p.eng.set("DOCKER_FAIL", fail)
			names, v := rows(t, p.status())
			if v["highest"] != "unknown" {
				t.Errorf("highest %q; want unknown", v["highest"])
			}
			if v["values"] != "unknown" {
				t.Errorf("values %q; want unknown", v["values"])
			}
			if got := siteNames(t, names); len(got) != 0 {
				t.Errorf("SITE_ rows %v; want none", got)
			}
		})
	}
}

// Criterion 2 and 3: registry and backends.
func TestStatusRegistryAndBackends(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		setup              func(p *pollStage)
		registry, backends string
	}{
		{"a registry with an owner", func(p *pollStage) {
			p.eng.setService(plBackend, service{Image: "ghcr.io/owner/nommie-backend:v1", Replicas: 3, Running: 3})
		}, "ghcr.io/owner", "3"},
		{"a registry with a port and a path", func(p *pollStage) {
			p.eng.setService(plBackend, service{Image: "reg.example:5000/a/b/nommie-backend:run0", Replicas: 1, Running: 1})
		}, "reg.example:5000/a/b", "1"},
		{"a digest after the tag", func(p *pollStage) {
			p.eng.setService(plBackend, service{
				Image: "ghcr.io/owner/nommie-backend:v1@sha256:" + strings.Repeat("b", 64), Replicas: 2, Running: 2,
			})
		}, "ghcr.io/owner", "2"},
		{"built on the host", func(p *pollStage) {
			p.eng.setService(plBackend, service{Image: "nommie-backend:run0", Replicas: 2, Running: 2})
		}, "none", "2"},
		{"no replicas wanted", func(p *pollStage) {
			p.eng.setService(plBackend, service{Image: "ghcr.io/owner/nommie-backend:v1", Replicas: 0, Running: 0})
		}, "ghcr.io/owner", "0"},
		{"no backend service", func(p *pollStage) {
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.removeService(plBackend)
		}, "-", "-"},
		{"the services cannot be listed", func(p *pollStage) { p.eng.set("DOCKER_FAIL", "service:ls") }, "unknown", "unknown"},
		{"the backend cannot be inspected", func(p *pollStage) { p.eng.set("DOCKER_FAIL", "service:inspect") }, "unknown", "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			c.setup(p)
			_, v := rows(t, p.status())
			if v["registry"] != c.registry {
				t.Errorf("registry %q; want %q", v["registry"], c.registry)
			}
			if v["backends"] != c.backends {
				t.Errorf("backends %q; want %q", v["backends"], c.backends)
			}
			p.wantOnlyLooked(t)
		})
	}
}

// Criterion 4: the secrets.
func TestStatusSecrets(t *testing.T) {
	t.Parallel()
	name := func(short string) string { return "nommie-" + plEnv + "_" + short }
	cases := []struct {
		name   string
		secret []string // kept in the swarm
		fail   string
		want   string
	}{
		{"all present", []string{name(realSecrets[0]), name(realSecrets[1]), name(realSecrets[2]), name(realSecrets[3])}, "", "all present"},
		{"none present", nil, "", "missing database_owner_password, database_password, google_client_secret, cloudflare_api_token"},
		{"some missing, in the stack's order", []string{name("database_password"), name("google_client_secret")}, "",
			"missing database_owner_password, cloudflare_api_token"},
		{"one missing", []string{name("database_owner_password"), name("database_password"), name("cloudflare_api_token")}, "",
			"missing google_client_secret"},
		{"secrets of another environment and longer names do not count",
			[]string{name("database_owner_password"), name("database_password"), name("google_client_secret"),
				"nommie-other_cloudflare_api_token", name("cloudflare_api_token_old"), "x" + name("cloudflare_api_token")}, "",
			"missing cloudflare_api_token"},
		{"the secrets cannot be listed", []string{name("database_password")}, "secret:ls", "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			p.useRealStacks()
			for _, s := range c.secret {
				p.eng.addSecret(s)
			}
			if c.fail != "" {
				p.eng.set("DOCKER_FAIL", c.fail)
			}
			_, v := rows(t, p.status())
			if v["secrets"] != c.want {
				t.Errorf("secrets %q; want %q", v["secrets"], c.want)
			}
			p.wantOnlyLooked(t)
		})
	}
}

// Criterion 4: a stack.yaml that names no secret needs none.
func TestStatusSecretsWhenStackNamesNone(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	p.write("deploy/stack.yaml", "services:\n  backend:\n    image: x\n\nvolumes:\n  site:\n", 0o644)
	_, v := rows(t, p.status())
	if v["secrets"] != "all present" {
		t.Errorf("secrets %q; want all present", v["secrets"])
	}
}

// Criterion 4: a secret added to stack.yaml is checked with no change to
// status.
func TestStatusChecksASecretAddedToTheStack(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "stack.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const last = "  cloudflare_api_token:\n    name: ${STACK:?}_cloudflare_api_token\n    external: true\n"
	if !strings.Contains(string(body), last) {
		t.Fatal("deploy/stack.yaml has no cloudflare_api_token secret in the form the test extends")
	}
	extended := strings.Replace(string(body), last, last+"  extra_token:\n    name: ${STACK:?}_extra_token\n    external: true\n", 1)
	for _, c := range []struct {
		name    string
		present bool
		want    string
	}{{"absent", false, "missing extra_token"}, {"present", true, "all present"}} {
		t.Run(c.name, func(t *testing.T) {
			p := realStatusStage(t)
			p.write("deploy/stack.yaml", extended, 0o644)
			if c.present {
				p.eng.addSecret("nommie-" + plEnv + "_extra_token")
			}
			_, v := rows(t, p.status())
			if v["secrets"] != c.want {
				t.Errorf("secrets %q; want %q", v["secrets"], c.want)
			}
		})
	}
}

// Criterion 5: values.
func TestStatusValues(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(p *pollStage)
		want  string
		sites bool
	}{
		{"stored", func(p *pollStage) {}, "stored", true},
		{"the configs cannot be listed", func(p *pollStage) { p.eng.set("DOCKER_FAIL", "config:ls") }, "unknown", false},
		{"the stored config cannot be read", func(p *pollStage) { p.eng.set("DOCKER_FAIL", "config:inspect") }, "unknown", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := realStatusStage(t)
			p.applied()
			c.setup(p)
			names, v := rows(t, p.status())
			if v["values"] != c.want {
				t.Errorf("values %q; want %q", v["values"], c.want)
			}
			if got := len(siteNames(t, names)) > 0; got != c.sites {
				t.Errorf("SITE_ rows present %v; want %v", got, c.sites)
			}
			p.wantOnlyLooked(t)
		})
	}
	t.Run("none stored", func(t *testing.T) {
		p := newPollStage(t)
		p.useRealStacks()
		p.poller(1, 1)
		names, v := rows(t, p.status())
		if v["values"] != "none stored" {
			t.Errorf("values %q; want none stored", v["values"])
		}
		if got := siteNames(t, names); len(got) != 0 {
			t.Errorf("SITE_ rows %v; want none", got)
		}
	})
}

// Criterion 6: a SITE_ row, stored alone or with the value in effect.
func TestStatusSiteRowsCompareWithWhatRuns(t *testing.T) {
	t.Parallel()
	v := exampleValues(t)
	t.Run("everything applied", func(t *testing.T) {
		p := realStatusStage(t)
		p.applied()
		res := p.status()
		want := baseWant(p)
		if res.stdout != want.String() {
			t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
		}
		p.wantOnlyLooked(t)
	})
	cases := []struct {
		name  string
		setup func(p *pollStage)
		row   string
		want  string
	}{
		{"the host differs, without https://", func(p *pollStage) {
			p.keepWithEnv("backend", "PUBLIC_URL=https://old.example.com")
		}, "SITE_HOST", "old.example.com -> " + v["SITE_HOST"]},
		{"the first service holding SITE_HOST is read: backend equal, caddy different", func(p *pollStage) {
			p.keepWithEnv("caddy", "SITE_ADDRESS=https://other.example.com")
		}, "SITE_HOST", v["SITE_HOST"]},
		{"the first service holding SITE_HOST is read: backend different, caddy equal", func(p *pollStage) {
			p.keepWithEnv("backend", "PUBLIC_URL=https://other.example.com")
		}, "SITE_HOST", "other.example.com -> " + v["SITE_HOST"]},
		{"a setting of Caddy", func(p *pollStage) {
			p.keepWithEnv("caddy", "DNS_ZONE=old.org", "DNS_LABEL="+v["SITE_DNS_LABEL"])
		}, "SITE_DNS_ZONE", "old.org -> " + v["SITE_DNS_ZONE"]},
		{"the poller's accepts", func(p *pollStage) {
			p.keepWithEnv("poller", "ACCEPTS=candidates", "DEPLOYS="+v["SITE_DEPLOYS"], "POLL_INTERVAL="+v["SITE_POLL_INTERVAL"])
		}, "SITE_ACCEPTS", "candidates -> releases"},
		{"the poller's deploys", func(p *pollStage) {
			p.keepWithEnv("poller", "ACCEPTS=releases", "DEPLOYS=poll", "POLL_INTERVAL="+v["SITE_POLL_INTERVAL"])
		}, "SITE_DEPLOYS", "poll -> manual"},
		{"the poller's interval", func(p *pollStage) {
			p.keepWithEnv("poller", "ACCEPTS="+v["SITE_ACCEPTS"], "DEPLOYS="+v["SITE_DEPLOYS"], "POLL_INTERVAL=60")
		}, "SITE_POLL_INTERVAL", "60 -> " + v["SITE_POLL_INTERVAL"]},
		{"the poller's interval is not set", func(p *pollStage) {
			p.keepWithEnv("poller", "ACCEPTS="+v["SITE_ACCEPTS"], "DEPLOYS="+v["SITE_DEPLOYS"])
		}, "SITE_POLL_INTERVAL", "unset -> " + v["SITE_POLL_INTERVAL"]},
		{"a value holding =, the same", func(p *pollStage) {
			p.storeValues(withLine(p.example(), "SITE_CLIENT_ID", "SITE_CLIENT_ID=a=b=="))
			p.keepWithEnv("backend", "PUBLIC_URL=https://"+v["SITE_HOST"], "GOOGLE_CLIENT_ID=a=b==")
		}, "SITE_CLIENT_ID", "a=b=="},
		{"a value holding =, different", func(p *pollStage) {
			p.storeValues(withLine(p.example(), "SITE_CLIENT_ID", "SITE_CLIENT_ID=a=b=="))
			p.keepWithEnv("backend", "PUBLIC_URL=https://"+v["SITE_HOST"], "GOOGLE_CLIENT_ID=a=c==")
		}, "SITE_CLIENT_ID", "a=c== -> a=b=="},
		{"the service exists without the setting", func(p *pollStage) {
			p.keepWithEnv("backend", "PUBLIC_URL=https://"+v["SITE_HOST"])
		}, "SITE_ADMIN_EMAIL", "unset -> " + v["SITE_ADMIN_EMAIL"]},
		{"a service with no environment at all", func(p *pollStage) {
			p.keepWithEnv("caddy")
		}, "SITE_DNS_LABEL", "unset -> " + v["SITE_DNS_LABEL"]},
		{"the service that holds it does not exist", func(p *pollStage) {
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.removeService("nommie-" + plEnv + "_caddy")
		}, "SITE_DNS_ZONE", v["SITE_DNS_ZONE"]},
		{"the first service of SITE_HOST does not exist, the second does", func(p *pollStage) {
			p.keepWithEnv("caddy", "SITE_ADDRESS=https://other.example.com")
			p.eng.removeService(plBackend)
		}, "SITE_HOST", v["SITE_HOST"]},
		{"the services cannot be listed", func(p *pollStage) {
			p.eng.set("DOCKER_FAIL", "service:ls")
		}, "SITE_DNS_ZONE", "unknown -> " + v["SITE_DNS_ZONE"]},
		{"the service cannot be inspected", func(p *pollStage) {
			p.eng.set("DOCKER_FAIL", "service:inspect")
		}, "SITE_DNS_ZONE", "unknown -> " + v["SITE_DNS_ZONE"]},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := realStatusStage(t)
			p.applied()
			c.setup(p)
			_, got := rows(t, p.status())
			if got[c.row] != c.want {
				t.Errorf("%s: %q; want %q", c.row, got[c.row], c.want)
			}
			p.wantOnlyLooked(t)
		})
	}
}

// Criterion 6: a variable that stack.public.yaml passes to no service is shown
// alone.
func TestStatusVariableNoServiceHolds(t *testing.T) {
	t.Parallel()
	p := realStatusStage(t)
	p.applied()
	example := p.example() + "\nSITE_UNUSED=anything\n"
	p.write("deploy/public.env.example", example, 0o644)
	p.storeValues(example)
	_, v := rows(t, p.status())
	if v["SITE_UNUSED"] != "anything" {
		t.Errorf("SITE_UNUSED %q; want anything", v["SITE_UNUSED"])
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// Criterion 7: a variable added to the example and passed to a service in
// stack.public.yaml is shown and compared, text around it removed.
func TestStatusNewVariable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, env, want string
	}{
		{"the same", "COLOUR=pre-red-post", "red"},
		{"different", "COLOUR=pre-blue-post", "blue -> red"},
		{"unset", "OTHER=1", "unset -> red"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := realStatusStage(t)
			p.applied()
			example := p.example() + "\n# A new one.\nSITE_COLOUR=red\n"
			p.write("deploy/public.env.example", example, 0o644)
			p.write("deploy/stack.public.yaml",
				readFile(t, filepath.Join(p.root, "deploy", "stack.public.yaml"))+"\n  worker:\n    environment:\n      COLOUR: pre-${SITE_COLOUR:?}-post\n", 0o644)
			p.storeValues(example)
			p.keepWithEnv("worker", c.env)
			names, v := rows(t, p.status())
			if v["SITE_COLOUR"] != c.want {
				t.Errorf("SITE_COLOUR %q; want %q", v["SITE_COLOUR"], c.want)
			}
			if sites := siteNames(t, names); len(sites) == 0 || sites[len(sites)-1] != "SITE_COLOUR" {
				t.Errorf("SITE_ rows %v; want SITE_COLOUR last, as the example lists it", sites)
			}
			p.wantOnlyLooked(t)
		})
	}
}

// Criterion 8: SITE_ALLOWED_EMAILS is a count with what changes.
func TestStatusAllowlist(t *testing.T) {
	t.Parallel()
	numbered := func(from, to int) string {
		var out []string
		for i := from; i <= to; i++ {
			out = append(out, "e"+strconv.Itoa(i)+"@x.com")
		}
		return strings.Join(out, ",")
	}
	const anyone = "empty, anyone may sign up"
	cases := []struct {
		name      string
		effect    string
		stored    string
		fail      string // DOCKER_FAIL
		noSetting bool   // the backend has no ALLOWED_EMAILS
		want      string
	}{
		{"the same, several", "a@x.com,b@x.com", "a@x.com,b@x.com", "", false, "2 entries"},
		{"the same, one", "a@x.com", "a@x.com", "", false, "1 entry"},
		{"the same, none", "", "", "", false, anyone},
		{"the same, only spaces and commas", " , ,", " , ,", "", false, anyone},
		{"duplicates by case count once", "a@x.com,A@x.com", "a@x.com,A@x.com", "", false, "1 entry"},
		{"a domain rule is one entry", "*@x.com,a@y.com", "*@x.com,a@y.com", "", false, "2 entries"},
		{"one added", numbered(1, 14), numbered(1, 14) + ",new@example.com", "", false,
			"14 entries -> 15, adds new@example.com"},
		{"all removed", "a@example.com,b@example.com", "", "", false,
			"2 entries -> " + anyone + ", removes a@example.com, b@example.com"},
		{"all removed, stored is only spaces and commas", "a@example.com", " , ", "", false,
			"1 entry -> " + anyone + ", removes a@example.com"},
		{"everyone gets a list", "", "a@x.com,b@x.com", "", false,
			anyone + " -> 2, adds a@x.com, b@x.com"},
		{"adds and removes", "a@x.com,b@x.com,c@x.com", "b@x.com,d@x.com,e@x.com", "", false,
			"3 entries -> 3, adds d@x.com, e@x.com, removes a@x.com, c@x.com"},
		{"lists in the order of their own value", "q@x.com,p@x.com,b@x.com", "z@x.com,y@x.com,b@x.com", "", false,
			"3 entries -> 3, adds z@x.com, y@x.com, removes q@x.com, p@x.com"},
		{"written trimmed and in lower case, counted once", "a@x.com", " N@X.com , n@x.com ", "", false,
			"1 entry -> 1, adds n@x.com, removes a@x.com"},
		{"a case change alone is not a change of entries", "a@x.com,b@x.com", "B@x.com, a@x.com", "", false,
			"2 entries -> 2, same entries"},
		{"spaces alone", "a@x.com", " a@x.com ", "", false, "1 entry -> 1, same entries"},
		{"a duplicate alone", "a@x.com", "a@x.com,A@x.com", "", false, "1 entry -> 1, same entries"},
		{"empty on both sides as text differing", " ,", "", "", false, anyone + " -> " + anyone + ", same entries"},
		{"in effect unknown", "", "a@x.com,b@x.com", "service:inspect", false, "unknown -> 2 entries"},
		{"in effect unset, with entries", "", "a@x.com", "", true, "unset -> 1 entry"},
		{"in effect unset, with none", "", "", "", true, "unset -> " + anyone},
		{"in effect unknown, with none stored", "", "", "service:inspect", false, "unknown -> " + anyone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := realStatusStage(t)
			p.applied()
			p.storeValues(withLine(p.example(), "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="+c.stored))
			if c.noSetting {
				p.keepWithEnv("backend", "PUBLIC_URL=https://"+exampleValues(t)["SITE_HOST"])
			} else {
				p.keepWithEnv("backend", "ALLOWED_EMAILS="+c.effect)
			}
			if c.fail != "" {
				p.eng.set("DOCKER_FAIL", c.fail)
			}
			res := p.status()
			_, v := rows(t, res)
			if got := v["SITE_ALLOWED_EMAILS"]; got != c.want {
				t.Errorf("SITE_ALLOWED_EMAILS %q; want %q", got, c.want)
			}
			p.wantOnlyLooked(t)
		})
	}
	t.Run("the list is never shown", func(t *testing.T) {
		p := realStatusStage(t)
		p.applied()
		p.storeValues(withLine(p.example(), "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="+numbered(1, 20)))
		p.keepWithEnv("backend", "ALLOWED_EMAILS="+numbered(1, 20))
		res := p.status()
		if strings.Contains(res.stdout, "e1@x.com") {
			t.Errorf("stdout shows the list:\n%s", res.stdout)
		}
	})
	t.Run("stored alone when no service holds it", func(t *testing.T) {
		p := realStatusStage(t)
		p.applied()
		p.eng.set("DOCKER_SERVICES", "kept")
		p.eng.removeService(plBackend)
		_, v := rows(t, p.status())
		if got := v["SITE_ALLOWED_EMAILS"]; got != "2 entries" {
			t.Errorf("SITE_ALLOWED_EMAILS %q; want 2 entries", got)
		}
	})
}

// Criterion 9: local staging prints registry, backends, secrets, values -, and
// no SITE_ rows.
func TestStatusForLocalSettings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		secrets []string
		want    string
	}{
		{"every secret", realSecrets, "all present"},
		{"none", nil, "missing database_owner_password, database_password, google_client_secret, cloudflare_api_token"},
		{"some", []string{"database_password", "cloudflare_api_token"}, "missing database_owner_password, google_client_secret"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			p.useRealStacks()
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.setService("nommie-local_backend", service{Image: "nommie-backend:run0", Replicas: 2, Running: 2})
			for _, s := range c.secrets {
				p.eng.addSecret("nommie-local_" + s)
			}
			// Another environment's secrets do not count.
			for _, s := range realSecrets {
				p.eng.addSecret("nommie-" + plEnv + "_" + s)
			}
			names, v := rows(t, p.run("", "status", "local"))
			for k, want := range map[string]string{"registry": "none", "backends": "2", "values": "-", "secrets": c.want} {
				if v[k] != want {
					t.Errorf("%s %q; want %q", k, v[k], want)
				}
			}
			if got := siteNames(t, names); len(got) != 0 {
				t.Errorf("SITE_ rows %v; want none", got)
			}
			p.wantOnlyLooked(t)
		})
	}
}

// status compares a SITE_ variable with what runs only when stack.public.yaml
// passes it as ${SITE_X:?} or ${SITE_X?}, alone on its line: any other form
// would show the stored value as applied.
func TestStackPublicPassesSiteVariablesInFormsStatusReads(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "deploy", "stack.public.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	read := regexp.MustCompile(`\$\{SITE_[A-Za-z0-9_]+:?\?\}`)
	reference := regexp.MustCompile(`\$\{?SITE_`)
	for i, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		mentions := len(reference.FindAllString(line, -1))
		if mentions == 0 {
			continue
		}
		if mentions != 1 || len(read.FindAllString(line, -1)) != 1 {
			t.Errorf("line %d, %q: pass one SITE_ variable a line, as ${SITE_X:?} or ${SITE_X?}", i+1, line)
		}
	}
}
