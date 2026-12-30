package deployscripts_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests are of what deploy/scripts/deploy does with SITE_DNS_RECORD,
// SITE_DNS_ZONE and the label it takes from SITE_HOST: the checks of the
// stored values, and the dynamic DNS import it writes into Caddy's set of
// files.

const (
	recordName = "SITE_DNS_RECORD"
	zoneName   = "SITE_DNS_ZONE"
	hostName   = "SITE_HOST"
)

// withDNS returns the example with the record and zone lines replaced, and
// SITE_HOST too unless host is empty. A record or zone of "-" leaves its line
// out.
func withDNS(example, record, zone, host string) string {
	for name, value := range map[string]string{recordName: record, zoneName: zone} {
		line := name + "=" + value
		if value == "-" {
			line = ""
		}
		example = withLine(example, name, line)
	}
	if host != "" {
		example = withLine(example, hostName, hostName+"="+host)
	}
	return example
}

// realDNSStage is a stage for a deploy of the public environment "check"
// holding the real dynamic DNS files of the repository, with these values
// stored, SITE_HOST being host unless that is empty.
func realDNSStage(t *testing.T, record, zone, host string) *stage {
	t.Helper()
	st := deployStage(t, "check")
	useRealDNSFiles(t, st)
	st.eng.addConfig(valuesConfig("check"), withDNS(st.example(), record, zone, host))
	return st
}

// useRealDNSFiles puts the repository's two dynamic DNS files in the stage.
func useRealDNSFiles(t *testing.T, st *stage) {
	t.Helper()
	for _, name := range []string{"dynamic-dns.dynamic", "dynamic-dns.manual"} {
		st.write("deploy/"+name, readFile(t, filepath.Join("..", "..", "deploy", name)), 0o644)
	}
}

// loadedDNSImport is the dynamic-dns file of the set Caddy was told to load.
func loadedDNSImport(t *testing.T, st *stage) string {
	t.Helper()
	set, ok := st.eng.caddyCurrent()
	if !ok {
		t.Fatal("no set was loaded")
	}
	return readFile(t, filepath.Join(st.eng.caddyVolume(), set, "dynamic-dns"))
}

// codeLines are the lines of a Caddyfile that are not comments.
func codeLines(body string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
		}
	}
	return out
}

// wantCommentAlone fails unless body holds at least one line, and every line
// of it is a comment.
func wantCommentAlone(t *testing.T, body string) {
	t.Helper()
	if strings.TrimSpace(body) == "" {
		t.Errorf("the file is empty; want a comment")
	}
	if lines := codeLines(body); len(lines) != 0 {
		t.Errorf("the file holds %q besides its comment; want a comment alone", lines)
	}
}

// Criterion 8: a public deploy whose stored values break any of criteria 1 to
// 6 is refused before it changes anything, naming the fault.
func TestDeployRefusesStoredDNSFaults(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	type fault struct {
		name, content string
		names         []string
	}
	faults := []fault{
		{"no record", withDNS(example, "-", "example.com", ""), []string{recordName}},
		{"an empty record", withDNS(example, "", "example.com", ""), []string{recordName}},
		{"a record of another word", withDNS(example, "auto", "example.com", ""), []string{recordName}},
		{"a record in capitals", withDNS(example, "Dynamic", "example.com", ""), []string{recordName}},
		{"dynamic with an empty zone", withDNS(example, "dynamic", "", ""), []string{zoneName}},
		{"manual with no zone line", withDNS(example, "manual", "-", ""), []string{zoneName}},
		{"a fault of the record with the others", withDNS(withLine(example, "SITE_HOST", ""), "auto", "a", ""),
			[]string{"SITE_HOST", recordName, zoneName}},
	}
	for _, record := range wordVariables[recordName] {
		for _, zone := range []string{"example", "example.com.", "-a.com", "a..com", "a com", "a}.com", "a;b.com", "a.com ", strings.Repeat("a", 64) + ".com"} {
			faults = append(faults, fault{record + " with the zone " + zone, withDNS(example, record, zone, ""), []string{zoneName}})
		}
		for _, host := range []string{"nommie.example.org", "notexample.com"} {
			faults = append(faults, fault{record + " with the host " + host, withDNS(example, record, "example.com", host), []string{hostName, zoneName}})
		}
		for _, host := range []string{"a b.example.com", ".example.com", "a..example.com", "nommie.example.com."} {
			faults = append(faults, fault{record + " with the host " + host, withDNS(example, record, "example.com", host), []string{"SITE_HOST is a DNS name, not " + host}})
		}
	}
	for _, f := range faults {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), f.content)
			res := st.deployRun("check")
			if res.code == 0 {
				t.Fatalf("exit 0; stderr %q", res.stderr)
			}
			for _, n := range f.names {
				if !strings.Contains(res.stderr, n) {
					t.Errorf("stderr %q does not name %s", res.stderr, n)
				}
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			if entries := st.eng.caddyEntries(); len(entries) != 0 {
				t.Errorf("a refused deploy left %v in Caddy's volume", entries)
			}
			st.wantNoLock(t, "check")
		})
	}
}

// Criterion 8: when the record is neither word or missing, the deploy names
// the record alone, not an empty zone as a further fault.
func TestDeployNamesTheRecordAloneWhenItIsFaulty(t *testing.T) {
	t.Parallel()
	for name, record := range map[string]string{"missing": "-", "empty": "", "neither word": "auto"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), withDNS(st.example(), record, "", ""))
			res := st.deployRun("check")
			if res.code == 0 {
				t.Fatalf("exit 0; stderr %q", res.stderr)
			}
			if !strings.Contains(res.stderr, recordName) {
				t.Errorf("stderr %q does not name %s", res.stderr, recordName)
			}
			if strings.Contains(res.stderr, zoneName) {
				t.Errorf("stderr %q names %s; want the record's fault alone", res.stderr, zoneName)
			}
		})
	}
}

// Criteria 3 to 6 as the deploy takes them: the values they allow are
// deployed.
func TestDeployTakesTheDNSValuesTheRulesAllow(t *testing.T) {
	t.Parallel()
	cases := []struct{ record, zone, host string }{
		{"dynamic", "example.com", "nommie.example.com"},
		{"dynamic", "my-site.co.uk", "my-site.co.uk"},
		{"dynamic", "example.org", "play.nommie.example.org"},
		{"manual", "", "nommie.example.com"},
		{"manual", "example.com", "nommie.example.com"},
		{"manual", "example.com", "example.com"},
		{"manual", "", "anything.example.org"},
	}
	for _, c := range cases {
		t.Run(c.record+" "+c.zone+" "+c.host, func(t *testing.T) {
			t.Parallel()
			st := realDNSStage(t, c.record, c.zone, c.host)
			res := st.deployRun("check")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if len(st.reloadCalls()) != 1 {
				t.Errorf("reload calls %v; want one", st.reloadCalls())
			}
		})
	}
}

// Criterion 9: with SITE_DNS_RECORD=dynamic, the set's dynamic-dns file holds,
// as its lines that are not comments, the block with the stored zone and the
// label taken from SITE_HOST, indented with tabs.
func TestDeployWritesTheDynamicDNSBlock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ zone, host, label string }{
		{"example.com", "nommie.example.com", "nommie"},
		{"example.com", "example.com", "@"},
		{"example.com", "play.nommie.example.com", "play.nommie"},
		{"my-site.co.uk", "my-site.co.uk", "@"},
		{"my-site.co.uk", "nommie.my-site.co.uk", "nommie"},
		{"nommie.example.com", "nommie.example.com", "@"},
		{"nommie.example.com", "play.nommie.example.com", "play"},
		{"example.org", "a.b.c.example.org", "a.b.c"},
	} {
		t.Run(c.zone+" "+c.host, func(t *testing.T) {
			t.Parallel()
			st := realDNSStage(t, "dynamic", c.zone, c.host)
			if res := st.deployRun("check"); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			want := []string{
				"dynamic_dns {",
				"\tprovider cloudflare {file./run/secrets/cloudflare_api_token}",
				"\tdomains {",
				"\t\t" + c.zone + " " + c.label,
				"\t}",
				"\tversions ipv4",
				"}",
			}
			if got := codeLines(loadedDNSImport(t, st)); !slices.Equal(got, want) {
				t.Errorf("the set's dynamic-dns holds %q; want %q", got, want)
			}
		})
	}
}

// Criterion 10: with SITE_DNS_RECORD=manual, the set's dynamic-dns file holds
// a comment alone, whatever the zone holds.
func TestDeployWritesACommentAloneForManual(t *testing.T) {
	t.Parallel()
	var written []string
	for _, c := range []struct{ name, zone, host string }{
		{"zone empty", "", ""},
		{"zone kept", "example.com", ""},
		{"zone kept, host the zone", "example.com", "example.com"},
		{"another zone kept", "my-site.co.uk", "play.nommie.my-site.co.uk"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := realDNSStage(t, "manual", c.zone, c.host)
			if res := st.deployRun("check"); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			body := loadedDNSImport(t, st)
			wantCommentAlone(t, body)
			if c.zone != "" && strings.Contains(body, c.zone) {
				t.Errorf("the file %q holds the stored %q", body, c.zone)
			}
			written = append(written, body)
		})
	}
	for _, body := range written {
		if body != written[0] {
			t.Errorf("the comment differs with the zone: %q and %q", written[0], body)
		}
	}
}

// Criterion 11: local staging's set always holds the comment alone of
// criterion 10, whatever the caller's environment says.
func TestLocalStagingWritesACommentAlone(t *testing.T) {
	t.Parallel()
	for name, extra := range map[string][]string{
		"nothing said":      nil,
		"a dynamic record":  {recordName + "=dynamic", zoneName + "=example.com"},
		"a manual record":   {recordName + "=manual"},
		"only a zone given": {zoneName + "=example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			useRealDNSFiles(t, st)
			if res := st.deployRun("local", extra...); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			wantCommentAlone(t, loadedDNSImport(t, st))
		})
	}
}

// renderMainStack renders the repository's main stack with the real Docker
// command, which needs no daemon, in the environment the deploy rendered it
// in, as the fake docker recorded it.
func renderMainStack(t *testing.T, st *stage) string {
	t.Helper()
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, docker, "stack", "config", "-c", "postgres.yaml", "-c", "stack.yaml", "-c", "stack.public.yaml")
	cmd.Dir = filepath.Join(repoRoot(t), "deploy")
	cmd.Env = os.Environ()
	for name, value := range st.eng.configEnv() {
		switch {
		case strings.HasPrefix(name, "DOCKER_"), slices.Contains([]string{"PATH", "HOME", "TMPDIR", "PWD", "OLDPWD", "SHLVL", "_"}, name):
			continue
		}
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker stack config: %v\n%s", err, out)
	}
	return string(out)
}

// Criterion 12: changing only the record, or the zone while dynamic, between
// two public deploys of one image tag changes the set, so that Caddy reloads
// the new one, and changes nothing in Caddy's service.
func TestDeployOfChangedDNSValuesReloadsAndLeavesCaddyAlone(t *testing.T) {
	t.Parallel()
	type values struct{ record, zone, host string }
	const host = "play.nommie.example.com"
	cases := []struct {
		name         string
		first, after values
	}{
		{"dynamic to manual", values{"dynamic", "example.com", host}, values{"manual", "example.com", host}},
		{"manual to dynamic", values{"manual", "example.com", host}, values{"dynamic", "example.com", host}},
		{"dynamic to manual with the zone emptied", values{"dynamic", "example.com", host}, values{"manual", "", host}},
		{"the zone, a part longer", values{"dynamic", "example.com", host}, values{"dynamic", "nommie.example.com", host}},
		{"the zone, a part shorter", values{"dynamic", "nommie.example.com", host}, values{"dynamic", "example.com", host}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := realDNSStage(t, c.first.record, c.first.zone, c.first.host)
			if res := st.deployRun("check"); res.code != 0 {
				t.Fatalf("first deploy: exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			firstSet, _ := st.eng.caddyCurrent()
			firstStack := renderMainStack(t, st)

			st.eng.addConfig(valuesConfig("check"), withDNS(st.example(), c.after.record, c.after.zone, c.after.host))
			if res := st.deployRun("check"); res.code != 0 {
				t.Fatalf("second deploy: exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			secondSet, _ := st.eng.caddyCurrent()
			secondStack := renderMainStack(t, st)

			if firstSet == "" || secondSet == "" || firstSet == secondSet {
				t.Errorf("the set was %q, then %q; want two different sets", firstSet, secondSet)
			}
			reloads := st.reloadCalls()
			if len(reloads) != 2 || !strings.Contains(reloads[1], "/etc/caddy/"+secondSet+"/Caddyfile") {
				t.Errorf("reload calls %v; want the second to load the set %s", reloads, secondSet)
			}
			first, second := serviceBlock(t, firstStack, "caddy"), serviceBlock(t, secondStack, "caddy")
			if first != second {
				t.Errorf("Caddy's service changed between the deploys:\n%s\nthen\n%s", first, second)
			}
			wantVolume(t, st, "current", secondSet)
		})
	}
}

// Criterion 10 and the set's hash: with manual, a change of the zone leaves the
// set as it was, since the file holds a comment alone.
func TestDeployOfManualKeepsTheSetWhateverTheZoneHolds(t *testing.T) {
	t.Parallel()
	st := realDNSStage(t, "manual", "example.com", "")
	if res := st.deployRun("check"); res.code != 0 {
		t.Fatalf("first deploy: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	first, _ := st.eng.caddyCurrent()
	st.eng.addConfig(valuesConfig("check"), withDNS(st.example(), "manual", "", ""))
	if res := st.deployRun("check"); res.code != 0 {
		t.Fatalf("second deploy: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if second, _ := st.eng.caddyCurrent(); second != first {
		t.Errorf("the set was %q, then %q; want one set", first, second)
	}
}

// Criterion 13: the rendered main stack gives Caddy no DNS_ZONE, DNS_LABEL or
// other DNS setting in its environment, whatever the stored values are.
func TestMainStackGivesCaddyNoDNSSetting(t *testing.T) {
	t.Parallel()
	for _, record := range wordVariables[recordName] {
		t.Run(record, func(t *testing.T) {
			t.Parallel()
			st := realDNSStage(t, record, "leakzone.example", "site.leakzone.example")
			if res := st.deployRun("check"); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			env := st.eng.configEnv()
			if env[zoneName] != "leakzone.example" || env[recordName] != record {
				t.Fatalf("the stack was rendered with %s=%q, %s=%q; want the stored values in reach",
					recordName, env[recordName], zoneName, env[zoneName])
			}
			out := renderMainStack(t, st)
			block := serviceBlock(t, out, "caddy")
			if !strings.Contains(block, "SITE_ADDRESS") {
				t.Fatalf("Caddy's service shows no SITE_ADDRESS, so the block was not read:\n%s", block)
			}
			if strings.Contains(strings.ToUpper(block), "DNS") {
				t.Errorf("Caddy's service holds a DNS setting:\n%s", block)
			}
			for _, name := range []string{"DNS_ZONE", "DNS_LABEL", "DNS_RECORD"} {
				if strings.Contains(out, name) {
					t.Errorf("the rendered stack holds %s", name)
				}
			}
		})
	}
}
