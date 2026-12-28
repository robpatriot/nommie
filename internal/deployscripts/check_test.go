package deployscripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// deploy/scripts/check, the deployer's command for it, and the rules for stored
// values it shares with a deploy.

// needsSecrets are the secrets the public stacks name.
var needsSecrets = []string{"cloudflare_api_token", "database_owner_password", "database_password", "google_client_secret"}

const needsNoValues = "no values are stored"

func needsSecretLine(name string) string { return "the secret " + name + " is missing" }

// needsBare is a stage with the real public stack files, and nothing in the
// swarm.
func needsBare(t *testing.T) *stage {
	t.Helper()
	st := newStage(t)
	st.useRealStacks()
	for _, name := range []string{"migrate.yaml", "publish.yaml"} {
		body, err := os.ReadFile(filepath.Join("..", "..", "deploy", name))
		if err != nil {
			t.Fatal(err)
		}
		st.write("deploy/"+name, string(body), 0o644)
	}
	return st
}

func (st *stage) addNeededSecrets(environment string, without ...string) {
	st.tb.Helper()
	for _, name := range needsSecrets {
		if !slices.Contains(without, name) {
			st.eng.addSecret("nommie-" + environment + "_" + name)
		}
	}
}

// needsReady is a stage whose environment check has everything.
func needsReady(t *testing.T) *stage {
	t.Helper()
	st := needsBare(t)
	st.addNeededSecrets("check")
	st.eng.addConfig(valuesConfig("check"), st.example())
	return st
}

func outLines(out string) []string {
	if out == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// wantFaults checks an exit of 3 with exactly these lines, in any order.
func wantFaults(t *testing.T, res result, want ...string) {
	t.Helper()
	got := outLines(res.stdout)
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if res.code != 3 || !slices.Equal(got, want) {
		t.Errorf("exit %d, stdout %q, stderr %q; want 3 and the lines %q", res.code, res.stdout, res.stderr, want)
	}
}

// Criterion 1.
func TestNeedsCheckPassesWithNoFault(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	for name, stored := range map[string]string{
		"the example":                     example,
		"emails left empty":               withLine(example, "SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="),
		"no zone with a manual record":    withLine(withLine(example, "SITE_DNS_RECORD", "SITE_DNS_RECORD=manual"), "SITE_DNS_ZONE", "SITE_DNS_ZONE="),
		"the site is the zone":            withLine(example, "SITE_HOST", "SITE_HOST=example.com"),
		"two backends and polling":        withLine(withBackends(example, "2"), "SITE_DEPLOYS", "SITE_DEPLOYS=poll"),
		"candidates and a short interval": withLine(withLine(example, "SITE_ACCEPTS", "SITE_ACCEPTS=candidates"), "SITE_POLL_INTERVAL", "SITE_POLL_INTERVAL=1"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsBare(t)
			st.addNeededSecrets("check")
			st.eng.addConfig(valuesConfig("check"), stored)
			res := st.run("", "check", "check")
			if res.code != 0 || res.stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0 and nothing", res.code, res.stdout, res.stderr)
			}
		})
	}
}

// needsFault is one faulty stored value: the line of the variable replaced
// (left out when empty), the deploy's message, and the values that no line of
// the check may quote.
type needsFault struct {
	name, variable, line string
	deploy               string
	secret               []string
	exact                string // the check's line, where the plan gives it
}

func needsFaultCases() []needsFault {
	const bad = "zqx@private.test"
	words := func(variable, allowed string) needsFault {
		return needsFault{name: "bad " + variable, variable: variable, line: variable + "=" + bad,
			deploy: variable + " is " + allowed + ", not " + bad, secret: []string{bad}}
	}
	return []needsFault{
		{name: "host missing", variable: "SITE_HOST", deploy: "SITE_HOST is missing"},
		{name: "host empty", variable: "SITE_HOST", line: "SITE_HOST=", deploy: "SITE_HOST is empty"},
		{name: "client id missing", variable: "SITE_CLIENT_ID", deploy: "SITE_CLIENT_ID is missing"},
		{name: "admin email empty", variable: "SITE_ADMIN_EMAIL", line: "SITE_ADMIN_EMAIL=", deploy: "SITE_ADMIN_EMAIL is empty"},
		{name: "allowed emails missing", variable: "SITE_ALLOWED_EMAILS", deploy: "SITE_ALLOWED_EMAILS is missing"},
		words("SITE_DEPLOYS", "poll or manual"),
		words("SITE_ACCEPTS", "candidates or releases"),
		words("SITE_DNS_RECORD", "dynamic or manual"),
		{name: "host no name", variable: "SITE_HOST", line: "SITE_HOST=" + bad, deploy: "SITE_HOST is a DNS name, not " + bad, secret: []string{bad}},
		{name: "host outside the zone", variable: "SITE_HOST", line: "SITE_HOST=zqx.elsewhere.test",
			deploy: "SITE_HOST is SITE_DNS_ZONE, example.com, or a DNS name in it, not zqx.elsewhere.test",
			secret: []string{"zqx", "example.com"}},
		{name: "zone of one part", variable: "SITE_DNS_ZONE", line: "SITE_DNS_ZONE=zqxzone",
			deploy: "SITE_DNS_ZONE is a DNS name of two parts or more, not zqxzone", secret: []string{"zqxzone"}},
		{name: "zone without the host", variable: "SITE_HOST", line: "SITE_DNS_ZONE=zqx.test",
			deploy: "SITE_HOST is SITE_DNS_ZONE, zqx.test, or a DNS name in it, not nommie.example.com",
			secret: []string{"zqx", "example.com"}},
		{name: "zone empty with dynamic", variable: "SITE_DNS_ZONE", line: "SITE_DNS_ZONE=", deploy: "SITE_DNS_ZONE is empty"},
		{name: "zone missing", variable: "SITE_DNS_ZONE", deploy: "SITE_DNS_ZONE is missing"},
		{name: "interval zero", variable: "SITE_POLL_INTERVAL", line: "SITE_POLL_INTERVAL=0",
			deploy: "SITE_POLL_INTERVAL is a whole number of seconds above 0, not 0"},
		{name: "backends missing", variable: "SITE_BACKENDS", deploy: "SITE_BACKENDS is missing", exact: "SITE_BACKENDS is missing"},
		{name: "backends no number", variable: "SITE_BACKENDS", line: "SITE_BACKENDS=zqxmany",
			deploy: "SITE_BACKENDS is a whole number above 0, not zqxmany", secret: []string{"zqxmany"},
			exact: "SITE_BACKENDS is a whole number above 0"},
	}
}

// stored is the example with the fault put in.
func (f needsFault) stored(example string) string {
	replaced := f.variable
	if name, _, ok := strings.Cut(f.line, "="); ok {
		replaced = name
	}
	return withLine(example, replaced, f.line)
}

// Criteria 2 and 25: one line for the fault, naming its variable and quoting
// no stored value.
func TestNeedsCheckNamesAFaultyValue(t *testing.T) {
	t.Parallel()
	for _, f := range needsFaultCases() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			st := needsBare(t)
			st.addNeededSecrets("check")
			st.eng.addConfig(valuesConfig("check"), f.stored(st.example()))
			res := st.run("", "check", "check")
			lines := outLines(res.stdout)
			if res.code != 3 || len(lines) != 1 {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 3 and one line", res.code, res.stdout, res.stderr)
			}
			if !strings.HasPrefix(lines[0], f.variable+" ") {
				t.Errorf("line %q; want it to name %s", lines[0], f.variable)
			}
			if f.exact != "" && lines[0] != f.exact {
				t.Errorf("line %q; want %q", lines[0], f.exact)
			}
			for _, value := range f.secret {
				if strings.Contains(res.stdout+res.stderr, value) {
					t.Errorf("output %q, stderr %q quote the stored %q", res.stdout, res.stderr, value)
				}
			}
		})
	}
}

// Criterion 7: the deploy refuses the same values, quoting them as before.
func TestNeedsDeployStillRefusesWithItsOwnMessages(t *testing.T) {
	t.Parallel()
	for _, f := range needsFaultCases() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "check")
			st.eng.addConfig(valuesConfig("check"), f.stored(st.example()))
			res := st.deployRun("check", "REGISTRY_TIMEOUT=3")
			want := "the values stored for check are not complete: " + f.deploy + "."
			if res.code != 1 || !strings.Contains(res.stderr, want) {
				t.Errorf("exit %d, stderr %q; want 1 and %q", res.code, res.stderr, want)
			}
			if calls := st.eng.calls("stack"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
		})
	}
}

// Criterion 2: every fault, one to a line, of values and of secrets.
func TestNeedsCheckPrintsEveryFault(t *testing.T) {
	t.Parallel()
	st := needsBare(t)
	st.addNeededSecrets("check", "google_client_secret", "database_password")
	stored := withLine(withLine(st.example(), "SITE_BACKENDS", ""), "SITE_CLIENT_ID", "SITE_CLIENT_ID=")
	st.eng.addConfig(valuesConfig("check"), stored)
	res := st.run("", "check", "check")
	lines := outLines(res.stdout)
	if res.code != 3 || len(lines) != 4 {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 3 and four lines", res.code, res.stdout, res.stderr)
	}
	for _, want := range []string{"SITE_BACKENDS is missing", needsSecretLine("google_client_secret"), needsSecretLine("database_password")} {
		if !slices.Contains(lines, want) {
			t.Errorf("lines %q lack %q", lines, want)
		}
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "SITE_CLIENT_ID ") }) {
		t.Errorf("lines %q name no SITE_CLIENT_ID", lines)
	}
}

// Criterion 2: only the stored values count.
func TestNeedsCheckReadsOnlyTheStoredValues(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_BACKENDS", ""))
	res := st.runWith([]string{"SITE_BACKENDS=2"}, "", "check", "check")
	wantFaults(t, res, "SITE_BACKENDS is missing")
}

// Criterion 2: a secret the environment's stacks name that the swarm lacks.
func TestNeedsCheckNamesAMissingSecret(t *testing.T) {
	t.Parallel()
	for _, name := range needsSecrets {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsBare(t)
			st.addNeededSecrets("check", name)
			// Neither another environment's nor a longer name will do.
			st.eng.addSecret("nommie-other_" + name)
			st.eng.addSecret("nommie-check_" + name + "_old")
			st.eng.addConfig(valuesConfig("check"), st.example())
			wantFaults(t, st.run("", "check", "check"), needsSecretLine(name))
		})
	}
}

// Criterion 2: the secrets of every stack of a public environment, the
// migration's, the publish step's and the public differences among them; local
// staging's differences are not among them.
func TestNeedsCheckReadsEveryStackOfThePublicSite(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	block := func(name string) string {
		return "secrets:\n  " + name + ":\n    name: ${STACK:?}_" + name + "\n    external: true\n"
	}
	st.write("deploy/stack.public.yaml", block("of_public"), 0o644)
	st.write("deploy/migrate.yaml", block("of_migrate"), 0o644)
	st.write("deploy/publish.yaml", block("of_publish"), 0o644)
	st.write("deploy/stack.local.yaml", block("of_local"), 0o644)
	wantFaults(t, st.run("", "check", "check"),
		needsSecretLine("of_public"), needsSecretLine("of_migrate"), needsSecretLine("of_publish"))
}

// Criterion 2: with nothing stored, and the secrets still checked.
func TestNeedsCheckWithNothingStored(t *testing.T) {
	t.Parallel()
	t.Run("all secrets", func(t *testing.T) {
		t.Parallel()
		st := needsBare(t)
		st.addNeededSecrets("check")
		// Configs that only begin with the name are not the values.
		st.eng.addConfig(valuesConfig("check")+"_old", st.example())
		wantFaults(t, st.run("", "check", "check"), needsNoValues)
	})
	t.Run("no secrets", func(t *testing.T) {
		t.Parallel()
		st := needsBare(t)
		want := []string{needsNoValues}
		for _, name := range needsSecrets {
			want = append(want, needsSecretLine(name))
		}
		wantFaults(t, st.run("", "check", "check"), want...)
	})
}

// Criterion 3.
func TestNeedsCheckWhenDockerCannotBeAsked(t *testing.T) {
	t.Parallel()
	for name, setting := range map[string][2]string{
		"the configs cannot be listed": {"DOCKER_FAIL", "config:ls"},
		"the values cannot be read":    {"DOCKER_FAIL", "config:inspect"},
		"the secrets cannot be listed": {"DOCKER_FAIL", "secret:ls"},
		"no swarm":                     {"DOCKER_NO_SWARM", "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsReady(t)
			st.eng.set(setting[0], setting[1])
			res := st.run("", "check", "check")
			if res.code != 1 || res.stdout != "" || res.stderr == "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 1, nothing on stdout and a reason", res.code, res.stdout, res.stderr)
			}
		})
	}
}

// Criterion 4.
func TestNeedsCheckUsage(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"no argument": nil, "two arguments": {"check", "extra"}, "local": {"local"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsReady(t)
			if res := st.run("", "check", args...); res.code != 2 || res.stdout != "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want 2 and nothing", res.code, res.stdout, res.stderr)
			}
		})
	}
}

var needsLooking = regexp.MustCompile(`^(config (ls|inspect)|secret (ls|inspect)|service (ls|inspect)) `)

// Criterion 5: no lock is taken or waited for, and nothing is changed.
func TestNeedsCheckTakesNoLockAndChangesNothing(t *testing.T) {
	t.Parallel()
	for name, faulty := range map[string]bool{"no fault": false, "faults": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsReady(t)
			want := 0
			if faulty {
				st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_BACKENDS", ""))
				want = 3
			}
			id := st.hold("check", "another deploy")
			before := len(st.eng.calls(""))
			res := st.run("", "check", "check")
			if res.code != want {
				t.Errorf("exit %d, stderr %q; want %d with the lock held by another", res.code, res.stderr, want)
			}
			st.wantLockHeld(t, "check", id)
			for _, call := range st.eng.calls("")[before:] {
				if call != "" && !needsLooking.MatchString(call+" ") {
					t.Errorf("docker call %q is not a look", call)
				}
			}
		})
	}
}

// Criterion 6.
func TestNeedsDeployerCheck(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		setup func(st *stage)
		env   string
		code  int
	}{
		"nothing missing": {func(*stage) {}, "check", 0},
		"a fault": {func(st *stage) {
			st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_BACKENDS", ""))
		}, "check", 3},
		"Docker cannot be asked": {func(st *stage) { st.eng.set("DOCKER_FAIL", "secret:ls") }, "check", 1},
		"local":                  {func(*stage) {}, "local", 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := needsReady(t)
			c.setup(st)
			direct := st.run("", "check", c.env)
			via := st.run("", "deployer", "check", c.env)
			if via.code != c.code || via.stdout != direct.stdout || via.code != direct.code {
				t.Errorf("deployer: exit %d, stdout %q, stderr %q; want %d and the check's own output %q",
					via.code, via.stdout, via.stderr, c.code, direct.stdout)
			}
		})
	}
	t.Run("usage", func(t *testing.T) {
		t.Parallel()
		st := needsReady(t)
		for _, args := range [][]string{{"check"}, {"check", "check", "extra"}} {
			if res := st.run("", "deployer", args...); res.code != 2 {
				t.Errorf("args %q: exit %d, stderr %q; want 2", args, res.code, res.stderr)
			}
		}
	})
}

// Criteria 2 and 25, over any mix of faulty values and missing secrets: the
// check names each faulty variable once and each missing secret, and no stored
// value, an email address above all, is in what it prints.
func TestNeedsCheckPropertyNamesEveryFaultAndQuotesNothing(t *testing.T) {
	t.Parallel()
	st := needsBare(t)
	example := readExample(t)
	variables := exampleVariables(t)
	rapid.Check(t, func(rt *rapid.T) {
		st.eng.fresh()
		// Every stored value that is not left as the example's holds this.
		mark := "zqx" + rapid.StringMatching(`[a-z0-9]{6}`).Draw(rt, "mark")
		email := mark + "@private.test"
		kind := map[string]string{}
		draw := func(variable string, kinds ...string) string {
			kind[variable] = rapid.SampledFrom(append([]string{"keep"}, kinds...)).Draw(rt, variable)
			return kind[variable]
		}
		stored := example
		put := func(variable, value string) { stored = withLine(stored, variable, variable+"="+value) }
		leave := func(variable string) { stored = withLine(stored, variable, "") }
		var faulty []string
		for _, v := range variables {
			var k string
			switch v {
			case "SITE_HOST":
				k = draw(v, "missing", "empty", "bad", "outside")
			case "SITE_DNS_ZONE":
				k = draw(v, "missing", "empty", "bad", "other")
			case "SITE_DNS_RECORD":
				k = draw(v, "missing", "empty", "bad", "manual")
			case "SITE_DEPLOYS", "SITE_ACCEPTS", "SITE_POLL_INTERVAL", "SITE_BACKENDS":
				k = draw(v, "missing", "empty", "bad")
			default:
				k = draw(v, "missing", "empty", "email")
			}
			switch k {
			case "missing":
				leave(v)
			case "empty":
				put(v, "")
			case "bad":
				// An email address is no word, number or DNS name.
				put(v, email)
			case "email":
				put(v, email)
			case "outside":
				put(v, mark+".elsewhere.test")
			case "other":
				put(v, mark+".test")
			case "manual":
				put(v, "manual")
			}
		}
		for _, v := range variables {
			switch kind[v] {
			case "missing", "bad":
				faulty = append(faulty, v)
			case "empty":
				switch v {
				case "SITE_ALLOWED_EMAILS":
				case "SITE_DNS_ZONE":
					// Only a dynamic record needs the zone.
					if kind["SITE_DNS_RECORD"] == "keep" {
						faulty = append(faulty, v)
					}
				default:
					faulty = append(faulty, v)
				}
			}
		}
		// A host and a zone that are both DNS names, and not the example's
		// pair, put the site outside the zone.
		host, zone := kind["SITE_HOST"], kind["SITE_DNS_ZONE"]
		if (host == "keep" || host == "outside") && (zone == "keep" || zone == "other") && (host != "keep" || zone != "keep") {
			faulty = append(faulty, "SITE_HOST")
		}
		without := []string{}
		for _, name := range needsSecrets {
			if rapid.Bool().Draw(rt, "without "+name) {
				without = append(without, name)
			}
		}
		st.addNeededSecrets("check", without...)
		st.eng.addConfig(valuesConfig("check"), stored)

		res := st.run("", "check", "check")
		var gotVariables, gotSecrets []string
		for _, line := range outLines(res.stdout) {
			if name, ok := strings.CutPrefix(line, "the secret "); ok {
				gotSecrets = append(gotSecrets, strings.TrimSuffix(name, " is missing"))
				continue
			}
			name, _, _ := strings.Cut(line, " ")
			gotVariables = append(gotVariables, name)
		}
		slices.Sort(gotVariables)
		slices.Sort(gotSecrets)
		slices.Sort(faulty)
		want := 0
		if len(faulty)+len(without) > 0 {
			want = 3
		}
		if res.code != want || !slices.Equal(gotVariables, faulty) || !slices.Equal(gotSecrets, without) {
			rt.Fatalf("stored %q without %v: exit %d, stdout %q, stderr %q; want %d, faults of %v",
				stored, without, res.code, res.stdout, res.stderr, want, faulty)
		}
		for _, value := range []string{mark, "@", "example.com", "apps.googleusercontent.com"} {
			if strings.Contains(res.stdout+res.stderr, value) {
				rt.Fatalf("stored %q: stdout %q, stderr %q hold %q of a stored value", stored, res.stdout, res.stderr, value)
			}
		}
	})
}
