package deployscripts_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// deployedPattern is the record of a deploy: one line, <UTC time> <version>
// <tag>, the time as deploy/scripts/lock writes its own.
var deployedPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z) (\S+) (\S+)\n$`)

func deployerName(environment string) string { return "nommie-deployer:" + environment }

func (st *stage) deployedConfig(environment string) string {
	return fmt.Sprintf(deployedOf, environment)
}

// indexOfCall returns the index of the first call that begins with prefix and
// ends with suffix, or -1.
func indexOfCall(calls []string, prefix, suffix string) int {
	for i, call := range calls {
		if strings.HasPrefix(call, prefix) && strings.HasSuffix(call, suffix) {
			return i
		}
	}
	return -1
}

// Criterion 9, with 12: once the main stack has converged the deploy names its
// deployer's image nommie-deployer:<environment> and records what it deployed,
// for local as for any other environment.
func TestDeployNamesItsDeployerAndRecordsTheDeploy(t *testing.T) {
	t.Parallel()
	// The four cases share out the environments and whether there was a deploy before.
	for i, c := range []struct {
		name  string
		extra []string
		want  string
	}{
		{"no version", nil, "none"},
		{"a version", []string{"DEPLOY_VERSION=v2027.3.1"}, "v2027.3.1"},
		{"a candidate", []string{"DEPLOY_VERSION=v2027.3.1-rc.2"}, "v2027.3.1-rc.2"},
		{"unknown", []string{"DEPLOY_VERSION=unknown"}, "unknown"},
	} {
		environment, earlier := environments[i%2], i/2%2 == 1
		t.Run(fmt.Sprintf("%s, %s, an earlier deploy: %v", environment, c.name, earlier), func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			if earlier {
				st.eng.setImageName(deployerName(environment), "the-deployer-of-an-earlier-deploy")
				st.eng.addConfig(st.deployedConfig(environment), "2027-01-01T00:00:00Z v2027.1.1 oldtag\n")
			}
			begin := time.Now()
			res := st.deployRun(environment, c.extra...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			prefix := ""
			if environment != "local" {
				prefix = publicPrefix
			}
			if got, ok := st.eng.imageName(deployerName(environment)); !ok || got != prefix+"nommie-deployer:"+deployTag {
				t.Errorf("%s names %q (named: %v); want %s", deployerName(environment), got, ok, prefix+"nommie-deployer:"+deployTag)
			}
			record, ok := st.eng.config(st.deployedConfig(environment))
			m := deployedPattern.FindStringSubmatch(record)
			if !ok || m == nil {
				t.Fatalf("record %q (kept %v); want one line <UTC time> <version> <tag>", record, ok)
			}
			if m[2] != c.want || m[3] != deployTag {
				t.Errorf("record %q; want version %s and tag %s", record, c.want, deployTag)
			}
			at, err := time.Parse(time.RFC3339, m[1])
			if err != nil || at.Before(begin.Add(-time.Minute)) || at.After(time.Now().Add(time.Minute)) {
				t.Errorf("record time %q (%v); want the UTC time of the deploy", m[1], err)
			}
		})
	}
}

// Criterion 9: the name and the record are made once the main stack's update
// has converged and before Caddy's files are reloaded or any later step runs,
// in the ordinary order and in the rollback order.
func TestDeployNamesItsDeployerBetweenTheMainStackAndTheLaterSteps(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, rollback := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, rollback: %v", environment, rollback), func(t *testing.T) {
				st := deployStage(t, environment)
				if rollback {
					images := st.imagesOf(environment, deployTag)
					target := images[0]
					running := strings.Replace(target, deployTag, "oldtag", 1)
					st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
					st.eng.set("DOCKER_RUNNING_IMAGE", running+"@sha256:0000")
					st.eng.set("DOCKER_TIMES", running+"=1700000100 "+target+"=1700000000")
				}
				if res := st.deployRun(environment); res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}
				calls := st.eng.calls("")
				stack := "nommie-" + environment
				main := indexOfCall(calls, "stack deploy", " "+stack)
				publish := indexOfCall(calls, "stack deploy", " "+stack+"-publish")
				tag := indexOfCall(calls, "image tag ", "")
				record := indexOfCall(calls, "config create "+st.deployedConfig(environment), "")
				reload := indexOfCall(calls, "exec caddy-container", "")
				site := indexOfCall(calls, "run ", "")
				for name, i := range map[string]int{"main stack": main, "publish": publish, "image tag": tag, "record": record, "reload": reload, "site check": site} {
					if i < 0 {
						t.Fatalf("no call for the %s in %v", name, calls)
					}
				}
				for name, i := range map[string]int{"image tag": tag, "record": record} {
					if i < main {
						t.Errorf("the %s is made at %d, before the main stack's update at %d", name, i, main)
					}
					if i > reload || i > site {
						t.Errorf("the %s is made at %d, after Caddy's reload at %d or the site check at %d", name, i, reload, site)
					}
					if !rollback && i > publish {
						t.Errorf("the %s is made at %d, after the publish step at %d", name, i, publish)
					}
				}
			})
		}
	}
}

// Criterion 9: a later step that fails leaves the name and the record, since
// the backends run the tag.
func TestDeployLeavesTheNameAndRecordWhenALaterStepFails(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for name, fail := range map[string][]string{
			"Caddy refuses its files":          {"DOCKER_CADDY_REFUSE=refused"},
			"Caddy has no running container":   {"DOCKER_CADDY_CONTAINERS=0"},
			"the last check of the site fails": {"DOCKER_ASK_SITE_EXIT=1"},
		} {
			t.Run(environment+", "+name, func(t *testing.T) {
				st := deployStage(t, environment)
				res := st.deployRun(environment, append(fail, "DEPLOY_VERSION=v2027.3.1")...)
				if res.code == 0 {
					t.Fatal("exit 0; want the later step to fail the deploy")
				}
				prefix := ""
				if environment != "local" {
					prefix = publicPrefix
				}
				if got, ok := st.eng.imageName(deployerName(environment)); !ok || got != prefix+"nommie-deployer:"+deployTag {
					t.Errorf("%s names %q (named: %v); want %s", deployerName(environment), got, ok, prefix+"nommie-deployer:"+deployTag)
				}
				record, ok := st.eng.config(st.deployedConfig(environment))
				if m := deployedPattern.FindStringSubmatch(record); !ok || m == nil || m[2] != "v2027.3.1" || m[3] != deployTag {
					t.Errorf("record %q (kept %v); want version v2027.3.1 and tag %s", record, ok, deployTag)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
}

// Criterion 10: a deploy that fails before the main stack has converged leaves
// the name and the record as they were, whether or not there were any.
func TestDeployLeavesTheNameAndRecordWhenItFailsBeforeTheMainStackConverges(t *testing.T) {
	t.Parallel()
	const oldImage, oldRecord = "the-deployer-of-an-earlier-deploy", "2027-01-01T00:00:00Z v2027.1.1 oldtag\n"
	failures := []struct {
		name  string
		setup func(st *stage, environment string)
		env   []string
	}{
		{"the migration fails", func(st *stage, _ string) { st.eng.set("DOCKER_FAIL", "stack:deploy") }, nil},
		{"the stacks do not render", func(st *stage, _ string) { st.eng.set("DOCKER_FAIL", "stack:config") }, nil},
		{"an image is missing", func(st *stage, environment string) {
			st.eng.set("DOCKER_HAVE", strings.Join(st.imagesOf(environment, deployTag)[1:], " "))
		}, nil},
		{"the backend's update is rolled back", func(st *stage, environment string) {
			st.eng.setService(backendOf(environment), service{Replicas: 1, Running: 1})
			st.eng.setUpdates(backendOf(environment), "rollback_started", "rollback_completed")
		}, nil},
		{"Caddy's update is rolled back", func(st *stage, environment string) {
			st.eng.setService("nommie-"+environment+"_caddy", service{Replicas: 1, Running: 1})
			st.eng.setUpdates("nommie-"+environment+"_caddy", "rollback_completed")
		}, nil},
		{"an update stops paused", func(st *stage, environment string) {
			st.eng.setService("nommie-"+environment+"_caddy", service{Replicas: 1, Running: 1})
			st.eng.setUpdates("nommie-"+environment+"_caddy", "paused")
		}, nil},
	}
	// Each failure once, the cases sharing out the environments and the deploys before:
	// the script takes the same path to a failure in all of them.
	for i, f := range failures {
		environment, earlier := environments[i%2], i/2%2 == 1
		t.Run(fmt.Sprintf("%s, %s, an earlier deploy: %v", environment, f.name, earlier), func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			if earlier {
				st.eng.setImageName(deployerName(environment), oldImage)
				st.eng.addConfig(st.deployedConfig(environment), oldRecord)
			}
			f.setup(st, environment)
			if res := st.deployRun(environment, f.env...); res.code == 0 {
				t.Fatalf("exit 0; want the deploy to fail, stderr %q", res.stderr)
			}
			got, named := st.eng.imageName(deployerName(environment))
			record, recorded := st.eng.config(st.deployedConfig(environment))
			if earlier {
				if !named || got != oldImage {
					t.Errorf("%s names %q (named: %v); want it left as it was, %s", deployerName(environment), got, named, oldImage)
				}
				if !recorded || record != oldRecord {
					t.Errorf("record %q (kept %v); want it left as it was", record, recorded)
				}
				if id := st.eng.configID(st.deployedConfig(environment)); id != "added-"+st.deployedConfig(environment) {
					t.Errorf("the record has id %s; want the earlier config, not one made again", id)
				}
			} else {
				if named {
					t.Errorf("%s names %q; want no name", deployerName(environment), got)
				}
				if recorded {
					t.Errorf("record %q; want none", record)
				}
			}
			st.wantNoLock(t, environment)
		})
	}
}

// Criterion 11: when the tag or the config cannot be written the deploy stops
// there with a non-zero exit, like any step: nothing after it runs.
func TestDeployStopsWhenTheNameOrTheRecordCannotBeWritten(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for name, set := range map[string]func(st *stage){
			"the tag cannot be made":    func(st *stage) { st.eng.set("DOCKER_FAIL", "image:tag") },
			"the config cannot be made": func(st *stage) { st.eng.set("DOCKER_CONFIG_CREATE_FAIL_FOR", st.deployedConfig(environment)) },
		} {
			t.Run(environment+", "+name, func(t *testing.T) {
				st := deployStage(t, environment)
				set(st)
				res := st.deployRun(environment)
				if res.code == 0 {
					t.Fatalf("exit 0; want the deploy to stop, stderr %q", res.stderr)
				}
				if calls := st.eng.caddyExecCalls(); len(calls) != 0 {
					t.Errorf("Caddy's files were reloaded after the failure: %v", calls)
				}
				if stacks := st.stacksDeployed(); indexOf(stacks, "nommie-"+environment+"-publish") >= 0 {
					t.Errorf("stacks deployed %v; want no publish step after the failure", stacks)
				}
				if calls := st.eng.calls("run "); len(calls) != 0 {
					t.Errorf("the site was asked after the failure: %v", calls)
				}
				st.wantNoLock(t, environment)
			})
		}
	}
}
