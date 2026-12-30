package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The whole output of a public environment, with what each source gives: the
// swarm's configs, services, secrets and containers, Postgres and the registry.
func TestStatusProgramWholeOutput(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	p := realStatusStage(t)
	v := exampleValues(t)
	p.storeValues(withLine(p.example(), "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS=kept@x.example,new@x.example"))
	p.applied()
	p.eng.setService(plBackend, service{
		Image: p.prefix + "nommie-backend:run0", Replicas: 2, Running: 2,
		Labels: []string{"nommie.started-by=automatic", "nommie.version=v2027.2.1"},
		Env: []string{
			"PUBLIC_URL=https://" + v["SITE_HOST"],
			"GOOGLE_CLIENT_ID=old-client",
			"ALLOWED_EMAILS=kept@x.example,gone@x.example",
			"ADMIN_EMAIL=" + v["SITE_ADMIN_EMAIL"],
		},
	})
	p.eng.addConfig(fmt.Sprintf(deployedOf, plEnv), at+" v2027.2.1 run0\n")
	p.eng.addConfig(plRecord, at+" v2027.2.1\n")
	p.eng.addContainer(plContainer, container{Status: "exited", Exit: 3, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
	p.eng.set("DOCKER_SCHEMA_RECORD", "abc123 1767312000 1767225600 v2027.2.1 removal no")

	// A time zone far from UTC: the schema's time is in UTC all the same.
	res := p.runWith([]string{"TZ=Pacific/Auckland"}, "", "status", plEnv)
	want := "environment: " + plEnv + "\n" +
		"running: run0\n" +
		"version: v2027.2.1\n" +
		"last deployed: v2027.2.1 (run0) at " + at + "\n" +
		"schema: abc123 serves back to v2027.2.1 (2026-01-01T00:00:00Z)\n" +
		"held: no\n" +
		"polling: on\n" +
		"highest: v2027.3.1\n" +
		"last automatic: v2027.2.1 at " + at + "\n" +
		"last automatic result: failed, exit 3\n" +
		"registry: " + strings.TrimSuffix(p.prefix, "/") + "\n" +
		"backends: 2\n" +
		"secrets: all present\n" +
		"values: stored\n" +
		siteRows(t, map[string]string{
			"SITE_CLIENT_ID":      "old-client -> " + v["SITE_CLIENT_ID"],
			"SITE_ALLOWED_EMAILS": "2 entries -> 2, adds new@x.example, removes gone@x.example",
			"SITE_BACKENDS":       "2 -> 1",
		})
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if res.stdout != want {
		t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
	}
	if hint := "docker logs " + plContainer; !strings.Contains(res.stderr, hint) {
		t.Errorf("stderr %q does not say %q", res.stderr, hint)
	}
	// An entry that stays is part of the list and of no change to it.
	if strings.Contains(res.stdout+res.stderr, "kept@x.example") {
		t.Errorf("the list is shown: stdout %q, stderr %q", res.stdout, res.stderr)
	}
	p.wantOnlyLooked(t)
}

// A daemon that answers nothing costs every value it gives, and nothing else.
func TestStatusProgramWithDockerNotAnswering(t *testing.T) {
	t.Parallel()
	p := realStatusStage(t)
	const silent = "#!/bin/sh\necho 'Cannot connect to the Docker daemon' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(p.eng.bin, "docker"), []byte(silent), 0o755); err != nil {
		t.Fatal(err)
	}
	res := p.status()
	want := "environment: " + plEnv + "\n"
	for _, name := range []string{
		"running", "version", "last deployed", "schema", "held", "polling", "highest", "last automatic",
		"last automatic result", "registry", "backends", "secrets", "values",
	} {
		want += name + ": unknown\n"
	}
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if res.stdout != want {
		t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
	}
}

// The list of who may sign up is personal data: a status goes into logs and a
// deploy's report.
func TestStatusProgramNeverShowsTheAllowlist(t *testing.T) {
	t.Parallel()
	const list = "one@secret.example,two@secret.example"
	for name, fail := range map[string]string{"unchanged": "", "the services cannot be inspected": "service:inspect"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := realStatusStage(t)
			p.applied()
			p.storeValues(withLine(p.example(), "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="+list))
			p.keepWithEnv("backend", "ALLOWED_EMAILS="+list)
			p.eng.set("DOCKER_FAIL", fail)
			res := p.status()
			if res.code != 0 || !strings.Contains(res.stdout, "\nSITE_ALLOWED_EMAILS: ") {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and the row", res.code, res.stdout, res.stderr)
			}
			if strings.Contains(res.stdout+res.stderr, "@secret.example") {
				t.Errorf("the list is shown: stdout %q, stderr %q", res.stdout, res.stderr)
			}
		})
	}
}
