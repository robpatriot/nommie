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

// The deployer's check and the rules for stored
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

// The deploy's message may quote what is stored: this one quotes two values.
func TestDeployRefusesAStoredHostOutsideTheZone(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "check")
	st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_HOST", "SITE_HOST=zqx.elsewhere.test"))
	res := st.deployRun("check", "REGISTRY_TIMEOUT=3")
	const want = "the values stored for check are not complete: " +
		"SITE_HOST is SITE_DNS_ZONE, example.com, or a DNS name in it, not zqx.elsewhere.test."
	if res.code != 1 || !strings.Contains(res.stderr, want) {
		t.Errorf("exit %d, stderr %q; want 1 and %q", res.code, res.stderr, want)
	}
	if calls := st.eng.calls("stack"); len(calls) != 0 {
		t.Errorf("a refused deploy ran %v", calls)
	}
}

func TestNeedsCheckPassesWithNoFault(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	if res := st.run("", "check", "check"); res.code != 0 || res.stdout != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and nothing", res.code, res.stdout, res.stderr)
	}
}

// The image's entry point passes on what a poller of another version reads:
// the exit code and the lines.
func TestTheDeployerPassesOnWhatCheckAnswers(t *testing.T) {
	t.Parallel()
	st := needsReady(t)
	st.eng.addConfig(valuesConfig("check"), withLine(st.example(), "SITE_BACKENDS", ""))
	wantFaults(t, st.run("", "deployer", "check", "check"), "SITE_BACKENDS is missing")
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
