package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// realStatusStage is a status stage with the real stack files and the swarm
// holding every secret the real main stack names.
func realStatusStage(t *testing.T) *pollStage {
	t.Helper()
	p := newStatusStage(t)
	p.useRealStacks()
	for _, name := range realSecrets {
		p.eng.addSecret("nommie-" + plEnv + "_" + name)
	}
	return p
}

// realSecrets are the secrets of the main stack, in the order its files name
// them.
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
	p.keepWithEnv("caddy", "SITE_ADDRESS=https://"+v["SITE_HOST"])
	p.keepWithEnv("poller", "ACCEPTS="+v["SITE_ACCEPTS"], "DEPLOYS="+v["SITE_DEPLOYS"], "POLL_INTERVAL="+v["SITE_POLL_INTERVAL"])
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// A secret of another environment does not stand for one that is missing.
func TestStatusNamesTheSecretsThatAreMissing(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	p.useRealStacks()
	for _, s := range []string{"database_password", "cloudflare_api_token"} {
		p.eng.addSecret("nommie-" + plEnv + "_" + s)
	}
	for _, s := range realSecrets {
		p.eng.addSecret("nommie-other_" + s)
	}
	if res, want := p.status(), "\nsecrets: missing database_owner_password, google_client_secret\n"; !strings.Contains(res.stdout, want) {
		t.Errorf("stdout %q; want the line %q", res.stdout, want)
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
