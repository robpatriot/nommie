package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// These tests run the real deploy/scripts/deploy and its check of the schema
// against the stand-in for docker, which gives the images' labels and the
// schema record.

const svRunningTag = "oldtag"

// svDeploy is a deploy stage for the rule: the running backend's image, when
// running is not nil, and the labels and schema record given.
func svDeploy(t *testing.T, environment string, running *svRunning, target svBuild, stored *svBuild) *stage {
	t.Helper()
	st := deployStage(t, environment)
	images := st.imagesOf(environment, deployTag)
	image := images[0]
	times := []string{image + "=" + strconv.FormatInt(target.at, 10)}
	if running != nil {
		old := strings.Replace(image, deployTag, running.tag, 1)
		st.eng.set("DOCKER_HAVE", strings.Join(append(slices.Clone(images), old), " "))
		st.eng.set("DOCKER_RUNNING_IMAGE", old+"@sha256:0000")
		times = append(times, old+"="+strconv.FormatInt(running.at, 10))
	}
	st.eng.set("DOCKER_TIMES", strings.Join(times, " "))
	st.eng.set("DOCKER_SERVES", image+"="+strconv.FormatInt(target.boundary, 10)+","+target.name+","+target.reason)
	st.eng.set("DOCKER_TAGS_AS_HELD", image+"="+svYesNo(target.held))
	if stored != nil {
		st.eng.set("DOCKER_SCHEMA_RECORD", stored.record())
	}
	return st
}

// svWantUntouched fails unless the deploy was refused with nothing changed: no
// stack deployed or removed, no service changed, nothing run or named, and the
// lock released.
func svWantUntouched(t *testing.T, st *stage, environment string, res result) {
	t.Helper()
	if res.code == 0 {
		t.Fatalf("exit 0; want the deploy refused, stderr %q", res.stderr)
	}
	for _, prefix := range []string{"stack deploy", "stack rm", "service update", "service rm", "image tag", "run ", "create ",
		"config create nommie-" + environment + "_deployed", "exec -i -u", "pull "} {
		if calls := st.eng.calls(prefix); len(calls) != 0 {
			t.Errorf("a refused deploy ran %v", calls)
		}
	}
	if calls := st.eng.caddyExecCalls(); slices.ContainsFunc(calls, func(c string) bool { return strings.Contains(c, "caddy-container") }) {
		t.Errorf("a refused deploy ran %v", calls)
	}
	st.wantNoLock(t, environment)
}

// svLinesHolding are the lines of the log, apart from the one saying how the
// deploy ended, that hold the text.
func svLinesHolding(res result, text string) string {
	var out []string
	for _, line := range strings.Split(withoutOutcome(res.stderr), "\n") {
		if strings.Contains(line, text) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// Criteria 7, 12 and 14: a refused deploy, by a person or automatic, on local
// staging or a public environment, ends before the migration with nothing
// changed and says why.
func TestDeployRefusesWhatTheSchemaCannotServe(t *testing.T) {
	t.Parallel()
	// Each refusal once, the cases sharing out the environments and the starters:
	// TestServesExamples asks for every one in both environments. A refusal
	// over another first migration names a way out that depends on the
	// environment the deploy passes on, so it is made in both.
	refused := slices.DeleteFunc(svCases(), func(c svCase) bool { return c.allowed })
	for i, c := range refused {
		by := []string{"manual", "automatic"}[i/2%2]
		in := environments[i%2 : i%2+1]
		if strings.HasSuffix(c.name, "over another first migration") {
			in = environments
		}
		for _, environment := range in {
			t.Run(environment+", "+c.name+", "+by, func(t *testing.T) {
				t.Parallel()
				running := c.running
				if running != nil {
					running = &svRunning{svRunningTag, running.at}
				}
				target := c.target
				target.tag = deployTag
				st := svDeploy(t, environment, running, target, c.stored)
				res := st.deployRun(environment, "DEPLOY_STARTED_BY="+by, "REGISTRY_TIMEOUT=3")
				svWantUntouched(t, st, environment, res)
				message := svLinesHolding(res, svJudge(running, target, c.stored).n.reason)
				svCheckMessage(t, environment, message, running, target, c.stored)
			})
		}
	}
}

// Criteria 7, 14, 19 and 20: an allowed deploy goes on to the migration.
func TestDeployGoesOnWhenTheSchemaServes(t *testing.T) {
	t.Parallel()
	for _, c := range svCases() {
		if !c.allowed {
			continue
		}
		for _, environment := range environments {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				running := c.running
				if running != nil {
					running = &svRunning{svRunningTag, running.at}
				}
				target := c.target
				target.tag = deployTag
				st := svDeploy(t, environment, running, target, c.stored)
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if stacks := st.stacksDeployed(); indexOf(stacks, "nommie-"+environment+"-migrate") < 0 {
					t.Errorf("stacks deployed %v; want the migration run", stacks)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
}

// Criterion 7: the schema record is read through psql in Postgres's container
// as nommie, before the migration job runs.
func TestDeployReadsTheSchemaRecordBeforeTheMigration(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			if res := st.deployRun(environment); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			read := func(file string) string {
				body, err := os.ReadFile(filepath.Join(st.eng.state, "schema-record", "1", file))
				if err != nil {
					t.Fatalf("the schema record was not asked for: %v", err)
				}
				return string(body)
			}
			args := strings.Split(read("args"), "\n")
			for flag, value := range map[string]string{"-U": "nommie", "-d": "nommie"} {
				if i := slices.Index(args, flag); i < 0 || i+1 >= len(args) || args[i+1] != value {
					t.Errorf("arguments %q; want %s %s", args, flag, value)
				}
			}
			if !slices.Contains(args, "psql") || !strings.Contains(read("stdin"), "schema_record") {
				t.Errorf("asked %q with %q; want psql asked for schema_record", args, read("stdin"))
			}
			calls := st.eng.calls("")
			asked := indexOfCall(calls, "exec -i postgres-container", "")
			migrate := indexOfCall(calls, "stack deploy", " nommie-"+environment+"-migrate")
			if asked < 0 || migrate < 0 || asked > migrate {
				t.Errorf("the record is asked for at call %d and the migration deployed at %d; want it asked first", asked, migrate)
			}
		})
	}
}

// Criterion 8: an image of the target or of the running backend that lacks
// what the check compares refuses the deploy, and the message says which.
func TestDeployRefusesAnImageWithoutItsRecord(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, c := range []struct {
			name, label string
			ofRunning   bool
		}{
			{"the target with no commit time", "DOCKER_TIMES", false},
			{"the target with no boundary", "DOCKER_SERVES", false},
			{"the running backend with no commit time", "DOCKER_TIMES", true},
		} {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				running := &svRunning{svRunningTag, svAt(1)}
				target := svBuild{tag: deployTag, at: svAt(2), name: "all", reason: "history"}
				st := svDeploy(t, environment, running, target, nil)
				image := st.imagesOf(environment, deployTag)[0]
				old := strings.Replace(image, deployTag, svRunningTag, 1)
				lacking, other := image, old
				if c.ofRunning {
					lacking, other = old, image
				}
				if c.label == "DOCKER_TIMES" {
					at := map[string]string{image: strconv.FormatInt(target.at, 10), old: strconv.FormatInt(running.at, 10)}
					at[lacking] = ""
					st.eng.set("DOCKER_TIMES", image+"="+at[image]+" "+old+"="+at[old])
				} else {
					st.eng.set("DOCKER_SERVES", image+"=")
				}
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				svWantUntouched(t, st, environment, res)
				if said := svLinesHolding(res, lacking); said == "" {
					t.Errorf("stderr %q does not name %s, which lacks it (not %s)", res.stderr, lacking, other)
				}
			})
		}
	}
}

// Criterion 8: a database whose Postgres cannot be asked for the schema record
// refuses the deploy.
func TestDeployRefusesWhenTheSchemaRecordCannotBeRead(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for name, fault := range map[string][2]string{
			"psql fails":            {"DOCKER_SCHEMA_RECORD_FAIL", "psql: error: the server closed the connection"},
			"a role is missing":     {"DOCKER_SCHEMA_RECORD_FAIL", `psql: error: connection to server on socket "/var/run/postgresql/.s.PGSQL.5432" failed: FATAL:  role "nommie_app" does not exist`},
			"no Postgres container": {"DOCKER_POSTGRES_CONTAINERS", "0"},
			"two containers":        {"DOCKER_POSTGRES_CONTAINERS", "2"},
			"Docker cannot list":    {"DOCKER_POSTGRES_PS_FAIL", "the listing fails"},
		} {
			t.Run(environment+", "+name, func(t *testing.T) {
				t.Parallel()
				st := deployStage(t, environment)
				st.eng.set(fault[0], fault[1])
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				svWantUntouched(t, st, environment, res)
				if svLinesHolding(res, "schema record") == "" {
					t.Errorf("stderr %q does not say that the schema record cannot be read", res.stderr)
				}
			})
		}
	}
}

// Criteria 8 and 20, with the plan's notes: a database with no schema record,
// one never migrated included, is no refusal.
func TestDeployTakesNoRecordForNone(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			target := svBuild{tag: deployTag, at: svAt(5), boundary: svAt(5), name: "none", reason: "first-migration"}
			st := svDeploy(t, environment, nil, target, nil)
			res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if stacks := st.stacksDeployed(); indexOf(stacks, "nommie-"+environment+"-migrate") < 0 {
				t.Errorf("stacks deployed %v; want the migration run", stacks)
			}
		})
	}
}

// Criterion 9: the deploy warns of a record made from the tags as held, and
// goes on.
func TestDeployWarnsOfTagsAsHeld(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, c := range []struct {
			name                   string
			targetHeld, storedHeld bool
			storedAt               int
			want                   bool
		}{
			{"neither", false, false, 1, false},
			{"the target", true, false, 1, true},
			{"the newer stored record", false, true, 5, true},
			{"an older stored record", false, true, 1, false},
		} {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				target := svBuild{tag: deployTag, at: svAt(3), name: "all", reason: "history", held: c.targetHeld}
				stored := svBuild{tag: "storedtag", at: svAt(c.storedAt), name: "all", reason: "history", held: c.storedHeld}
				st := svDeploy(t, environment, nil, target, &stored)
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				if said := svLinesHolding(res, "tags-as-held"); (said != "") != c.want {
					t.Errorf("warned %q; want a warning: %v", said, c.want)
				}
			})
		}
	}
}

// Criterion 7, with the plan's notes: a backend service with no replica counts
// as no running backend, whatever its image says.
func TestDeployTakesABackendWithNoReplicaForNone(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, c := range []struct {
			name     string
			replicas int
			noTime   bool
			allowed  bool
		}{
			{"one replica, not served", 1, false, false},
			{"no replica, not served", 0, false, true},
			{"no replica, no commit time", 0, true, true},
		} {
			t.Run(environment+", "+c.name, func(t *testing.T) {
				t.Parallel()
				running := &svRunning{svRunningTag, svAt(1)}
				target := svBuild{tag: deployTag, at: svAt(5), boundary: svAt(2), name: "v2027.1.2", reason: "removal"}
				st := svDeploy(t, environment, running, target, nil)
				image := st.imagesOf(environment, deployTag)[0]
				old := strings.Replace(image, deployTag, svRunningTag, 1)
				st.eng.setService(backendOf(environment), service{Image: old, Replicas: c.replicas, Running: c.replicas})
				if c.noTime {
					st.eng.set("DOCKER_TIMES", image+"="+strconv.FormatInt(target.at, 10)+" "+old+"=")
				}
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				if !c.allowed {
					svWantUntouched(t, st, environment, res)
					return
				}
				if res.code != 0 {
					t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
			})
		}
	}
}

// Criterion 7, with the plan's notes: after a take-down, Postgres is started
// to read the schema record, and a refusal takes the stack down again. The
// stand-in does not keep a stack it is asked to deploy, so the test keeps the
// one the deploy makes beforehand, with no network.
func TestDeployRefusedAfterATakeDownLeavesNoStackUp(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			target := svBuild{tag: deployTag, at: svAt(1), name: "all", reason: "history"}
			stored := svBuild{tag: "storedtag", at: svAt(5), boundary: svAt(2), name: "v2027.1.2", reason: "removal"}
			st := svDeploy(t, environment, nil, target, &stored)
			stack := "nommie-" + environment
			st.eng.set("DOCKER_NETWORK_UP", "none")
			st.eng.set("DOCKER_SERVICES", "kept")
			st.eng.setService(stack+"_postgres", service{Replicas: 1, Running: 1})
			st.eng.addStack(stack)
			res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
			if res.code == 0 {
				t.Fatalf("exit 0; want the deploy refused, stderr %q", res.stderr)
			}
			if deployed := st.stacksDeployed(); !slices.Equal(deployed, []string{stack}) {
				t.Errorf("stacks deployed %v; want the main stack alone, and no migration", deployed)
			}
			if left := st.eng.stacks(); len(left) != 0 {
				t.Errorf("stacks left up %v; want none", left)
			}
			if calls := st.eng.calls("volume rm"); len(calls) != 0 {
				t.Errorf("a refused deploy ran %v", calls)
			}
			st.wantNoLock(t, environment)
			svCheckMessage(t, environment, svLinesHolding(res, "removal"), nil, target, &stored)
		})
	}
}

// Criterion 7: a deploy that finds no stack makes it with no backend, so that
// none meets a schema that has not been checked, and only then with those
// asked for.
func TestDeployMakesTheFirstStackWithNoBackend(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			st.eng.set("DOCKER_NETWORK_UP", "none")
			// A public environment takes its stored number, local staging the variable.
			if environment != "local" {
				st.eng.addConfig(valuesConfig(environment), withLine(st.example(), "SITE_BACKENDS", "SITE_BACKENDS=2"))
			}
			if res := st.deployRun(environment, "BACKEND_REPLICAS=2"); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := st.eng.stackReplicas("nommie-" + environment); !slices.Equal(got, []string{"0", "2"}) {
				t.Errorf("the main stack was deployed with %v backends; want 0, then 2", got)
			}
		})
	}
}
