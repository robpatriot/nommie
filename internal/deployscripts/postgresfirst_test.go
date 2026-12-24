package deployscripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run the real deploy/scripts/deploy against the stand-in for
// docker and read the order in which it deploys Postgres's file, the
// migration and the main stack.

var pfOrders = []string{"ordinary", "rollback"}

func pfPostgresOf(environment string) string { return "nommie-" + environment + "_postgres" }

// pfRunningStage is a deploy stage of an environment that already runs, whose
// backend runs an image older than the target, or for the rollback order a
// newer one. Postgres's service is kept, so that a test sets the states its
// update goes through.
func pfRunningStage(t *testing.T, environment, order string) *stage {
	t.Helper()
	st := deployStage(t, environment)
	images := st.imagesOf(environment, deployTag)
	target := images[0]
	running := strings.Replace(target, deployTag, "othertag", 1)
	st.eng.set("DOCKER_HAVE", strings.Join(append(images, running), " "))
	st.eng.set("DOCKER_RUNNING_IMAGE", running+"@sha256:0000")
	runningTime, targetTime := "1700000000", "1700000100"
	if order == "rollback" {
		runningTime, targetTime = targetTime, runningTime
	}
	st.eng.set("DOCKER_TIMES", running+"="+runningTime+" "+target+"="+targetTime)
	st.eng.setService(pfPostgresOf(environment), service{Replicas: 1, Running: 1})
	return st
}

// An ordinary deploy and a rollback deploy postgres.yaml alone, without
// --prune, after the schema record is read and before the migration, which
// starts only once Postgres's update has ended.
func TestDeployUpdatesPostgresAloneBeforeTheMigration(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, order := range pfOrders {
			t.Run(environment+", "+order, func(t *testing.T) {
				t.Parallel()
				st := pfRunningStage(t, environment, order)
				stack, postgres := "nommie-"+environment, pfPostgresOf(environment)
				st.eng.setUpdates(postgres, "updating", "updating", "updating", "completed")
				res := st.deployRun(environment)
				if res.code != 0 {
					t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
				}

				want := []string{stack + " postgres", stack + "-migrate", stack, stack + "-publish"}
				if order == "rollback" {
					want = []string{stack + " postgres", stack + "-migrate", stack + "-publish", stack}
				}
				if got := st.stacksDeployed(); !slices.Equal(got, want) {
					t.Fatalf("stacks deployed %v; want %v", got, want)
				}

				calls := st.eng.calls("")
				alone := slices.IndexFunc(calls, postgresAlone)
				migrate := indexOfCall(calls, "stack deploy", " "+stack+"-migrate")
				asked := indexOfCall(calls, "exec -i postgres-container", "")
				if asked < 0 || asked > alone {
					t.Errorf("the schema record is asked for at call %d and Postgres deployed at %d; want it asked first", asked, alone)
				}
				if strings.Contains(calls[alone], "--prune") {
					t.Errorf("Postgres was deployed as %q; want no --prune", calls[alone])
				}
				if n := strings.Count(calls[alone], " -c "); n != 1 {
					t.Errorf("Postgres was deployed as %q, with %d files; want postgres.yaml alone", calls[alone], n)
				}
				main := slices.IndexFunc(calls, func(c string) bool {
					return strings.HasPrefix(c, "stack deploy ") && strings.HasSuffix(c, " "+stack) && !postgresAlone(c)
				})
				if !strings.Contains(calls[main], "--prune") {
					t.Errorf("the main stack was deployed as %q; want --prune", calls[main])
				}

				asks := 0
				for _, call := range calls[alone:migrate] {
					if strings.HasPrefix(call, "service inspect "+postgres+" ") && strings.Contains(call, "UpdateStatus") {
						asks++
					}
				}
				if asks < 4 {
					t.Errorf("Postgres's update was asked about %d times before the migration; want at least 4, until it was completed", asks)
				}
				left, err := os.ReadFile(filepath.Join(st.eng.state, "services", postgres+".updates"))
				if err != nil || strings.TrimSpace(string(left)) != "completed" {
					t.Errorf("Postgres's update states left %q (%v); want only completed", left, err)
				}
			})
		}
	}
}

// On an environment that already runs, a deploy refused by the schema check
// has deployed nothing, Postgres's file included.
func TestDeployRefusedOnARunningEnvironmentDoesNotDeployPostgres(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		for _, order := range pfOrders {
			t.Run(environment+", "+order, func(t *testing.T) {
				t.Parallel()
				// The schema holds a removal at svAt(3): neither an older
				// target nor a newer one running an older backend is served.
				runningAt, targetAt := svAt(1), svAt(5)
				if order == "rollback" {
					runningAt, targetAt = svAt(5), svAt(1)
				}
				running := &svRunning{svRunningTag, runningAt}
				target := svBuild{tag: deployTag, at: targetAt, name: "all", reason: "history"}
				stored := svBuild{tag: "storedtag", at: svAt(6), boundary: svAt(3), name: "v2027.1.2", reason: "removal"}
				st := svDeploy(t, environment, running, target, &stored)
				res := st.deployRun(environment, "REGISTRY_TIMEOUT=3")
				svWantUntouched(t, st, environment, res)
			})
		}
	}
}

// A first deploy makes the whole main stack before the check, and updates
// Postgres between the check and the migration.
func TestFirstDeployUpdatesPostgresBetweenTheCheckAndTheMigration(t *testing.T) {
	t.Parallel()
	for _, environment := range environments {
		t.Run(environment, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			st.eng.set("DOCKER_NETWORK_UP", "none")
			stack := "nommie-" + environment
			if res := st.deployRun(environment); res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			want := []string{stack, stack + " postgres", stack + "-migrate", stack, stack + "-publish"}
			if got := st.stacksDeployed(); !slices.Equal(got, want) {
				t.Fatalf("stacks deployed %v; want %v", got, want)
			}
			calls := st.eng.calls("")
			first := indexOfCall(calls, "stack deploy", " "+stack)
			asked := indexOfCall(calls, "exec -i postgres-container", "")
			alone := slices.IndexFunc(calls, postgresAlone)
			if first >= asked || asked >= alone {
				t.Errorf("main stack at call %d, schema record at %d, Postgres at %d; want that order", first, asked, alone)
			}
		})
	}
}

// When Postgres's update is rolled back, stops paused or does not end, the
// deploy fails naming the service, and neither the migration nor the main
// stack's update runs.
func TestDeployStopsWhenThePostgresUpdateFails(t *testing.T) {
	t.Parallel()
	failures := []struct {
		name   string
		states []string
	}{
		{"rolled back", []string{"rollback_completed"}},
		{"rolled back after a while", []string{"updating", "rollback_started", "rollback_started", "rollback_completed"}},
		{"paused", []string{"paused"}},
		{"rollback paused", []string{"rollback_paused"}},
		{"rollback that does not end", []string{"rollback_started"}},
	}
	for _, environment := range environments {
		for _, order := range pfOrders {
			for _, c := range failures {
				t.Run(environment+", "+order+", "+c.name, func(t *testing.T) {
					t.Parallel()
					st := pfRunningStage(t, environment, order)
					postgres := pfPostgresOf(environment)
					st.eng.setUpdates(postgres, c.states...)
					res := st.deployRun(environment, "ROLLBACK_TIMEOUT=2")
					if res.code == 0 {
						t.Errorf("exit 0; want a failure, stderr %q", res.stderr)
					}
					if said := withoutReport(res.stderr); !strings.Contains(said, postgres) {
						t.Errorf("stderr %q does not name %s", said, postgres)
					}
					want := []string{"nommie-" + environment + " postgres"}
					if got := st.stacksDeployed(); !slices.Equal(got, want) {
						t.Errorf("stacks deployed %v; want %v alone", got, want)
					}
				})
			}
		}
	}
}
