package deploy_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/schema"
)

var (
	// before are the steps of a deploy over a stack that is up, down to the
	// migration.
	before = []string{"read range", "look at the services", "read the schema record", "deploy postgres", "deploy migrate"}
	// mainSteps are the main stack and what follows its convergence.
	mainSteps = []string{"deploy main", "name the image", "record the deploy", "copy the set", "reload", "point current"}
)

func steps(parts ...[]string) []string { return slices.Concat(parts...) }

func expect(t *testing.T, w *world, want []string) {
	t.Helper()
	if !slices.Equal(w.did, want) {
		t.Errorf("done:\n %q\nwant:\n %q", w.did, want)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("the deploy failed: %v", err)
	}
}

// Criteria 14, 15 and 19.
func TestOrder(t *testing.T) {
	publish := []string{"deploy publish"}
	site := []string{"ask the site"}
	ordinary := steps(before, mainSteps, publish, site)
	rollback := steps(before, publish, mainSteps, site)

	for _, c := range []struct {
		name    string
		prepare func(w *world)
		want    []string
	}{
		{"a newer target", func(w *world) { w.runs(1999); w.target(2000) }, ordinary},
		{"a target of the same commit time", func(w *world) { w.runs(2000); w.target(2000) }, ordinary},
		{"an older target", func(w *world) { w.runs(2001); w.target(2000) }, rollback},
		{"no backend service", func(w *world) { w.running = nil }, ordinary},
		{"a backend that wants no replica", func(w *world) {
			// Newer than the target and without a commit time: neither counts.
			none := 0
			w.running.Replicas = &none
			w.images = maps.Clone(w.images)
			w.images[w.image("nommie-backend:"+oldTag)] = map[string]string{}
		}, ordinary},
		{"a first deploy that polls", func(w *world) {
			w.first()
			w.values["SITE_DEPLOYS"] = "poll"
			w.services["poller"].wanted = 1
		}, steps([]string{"create network nommie-staging_edge of nommie-staging", "read range", "deploy first"},
			before[1:], mainSteps, publish, site, []string{"look at the poller"})},
	} {
		run(t, c.name, c.prepare, func(t *testing.T, w *world, err error) {
			ok(t, err)
			expect(t, w, c.want)
			if got, want := w.tagged, [2]string{prefix + "nommie-deployer:" + tag, "nommie-deployer:staging"}; got != want {
				t.Errorf("named %q, want %q", got, want)
			}
			if want := "v2027.2.1 " + tag; w.recorded != want {
				t.Errorf("recorded %q, want %q", w.recorded, want)
			}
		})
	}
}

// What each stack is deployed from and with: criteria 10, 14 and 15.
func TestStacks(t *testing.T) {
	run(t, "a public environment, first deploy", func(w *world) {
		w.first()
		w.backends = "7"
		w.values["SITE_BACKENDS"] = "3"
		w.services["backend"].wanted = 3
	}, func(t *testing.T, w *world, err error) {
		ok(t, err)
		main := []string{"postgres.yaml", "stack.yaml", "stack.public.yaml"}
		for name, want := range map[string][]string{
			"first": main, "main": main, "postgres": {"postgres.yaml"},
			"migrate": {"migrate.yaml"}, "publish": {"publish.yaml"},
		} {
			if !slices.Equal(w.files[name], want) {
				t.Errorf("%s was deployed from %q, want %q", name, w.files[name], want)
			}
		}
		for name, want := range map[string]string{
			"BACKEND_REPLICAS": "3", "POLLER_REPLICAS": "0", "EDGE_SUBNET": "10.0.7.0/24",
			"STACK": "nommie-staging", "IMAGE_TAG": tag, "IMAGE_PREFIX": prefix, "CADDY_TAG": caddyTag,
			"DEPLOY_STARTED_BY": "manual", "DEPLOY_VERSION": "v2027.2.1", "SITE_HOST": "nommie.example.com",
		} {
			if got := w.vars["main"][name]; got != want {
				t.Errorf("the main stack has %s=%q, want %q", name, got, want)
			}
		}
		if got := w.vars["first"]["BACKEND_REPLICAS"]; got != "0" {
			t.Errorf("the first stack has %s backends, want none", got)
		}
		if !strings.Contains(w.log.String(), "BACKEND_REPLICAS is ignored") {
			t.Errorf("no line says that BACKEND_REPLICAS is ignored")
		}
	})
	for _, c := range []struct{ name, given, want string }{
		{"local staging with a number", "2", "2"},
		{"local staging without one", "", "1"},
	} {
		run(t, c.name, func(w *world) {
			w.local()
			w.backends = c.given
			w.values = nil
			w.fail["values"] = errDaemon
			w.services["backend"].wanted = len(c.want)
		}, func(t *testing.T, w *world, err error) {
			ok(t, err)
			if got := w.vars["main"]["BACKEND_REPLICAS"]; got != c.want {
				t.Errorf("BACKEND_REPLICAS=%q, want %q", got, c.want)
			}
			if got, want := w.files["main"], []string{"postgres.yaml", "stack.yaml", "stack.local.yaml"}; !slices.Equal(got, want) {
				t.Errorf("the main stack was deployed from %q, want %q", got, want)
			}
			if got, want := w.files["migrate"], []string{"migrate.yaml", "migrate.local.yaml"}; !slices.Equal(got, want) {
				t.Errorf("the migration was deployed from %q, want %q", got, want)
			}
		})
	}
}

// Criterion 15: a step that fails ends the deploy, with no later step run.
func TestStepFails(t *testing.T) {
	create := "create network nommie-staging_edge of nommie-staging"
	upTo := func(parts []string, last string) []string {
		i := slices.Index(parts, last)
		return parts[:i+1]
	}
	ordinary := steps(before, mainSteps, []string{"deploy publish", "ask the site", "look at the poller"})
	rollback := steps(before, []string{"deploy publish"}, mainSteps)
	starting := []string{create, "read range", "deploy first", "look at the services"}

	for _, c := range []struct {
		name    string
		prepare func(w *world)
		want    []string
	}{
		{"the network cannot be made", func(w *world) { w.first(); w.fail["create network"] = errDaemon }, []string{create}},
		{"the first stack", func(w *world) { w.first(); w.fail["deploy first"] = errDaemon }, starting[:3]},
		{"Postgres never runs", func(w *world) { w.first(); w.services["postgres"].tasks = []task{} }, starting},
		{"no answer about Postgres", func(w *world) { w.first(); w.servicesDown = time.Hour }, starting},
		{"the update of Postgres", func(w *world) {
			w.services["postgres"].states = []change{{0, "paused"}}
		}, upTo(ordinary, "deploy postgres")},
		{"the deploy of Postgres", func(w *world) { w.fail["deploy postgres"] = errDaemon }, upTo(ordinary, "deploy postgres")},
		{"the deploy of the migration", func(w *world) { w.fail["deploy migrate"] = errDaemon }, upTo(ordinary, "deploy migrate")},
		{"the migration", func(w *world) { w.jobs["migrate"] = "failed" }, upTo(ordinary, "deploy migrate")},
		{"the deploy of the main stack", func(w *world) { w.fail["deploy main"] = errDaemon }, upTo(ordinary, "deploy main")},
		{"the main stack's update", func(w *world) {
			w.services["backend"].states = []change{{0, "rollback_completed"}}
		}, upTo(ordinary, "deploy main")},
		{"naming the image", func(w *world) { w.fail["tag"] = errDaemon }, upTo(ordinary, "name the image")},
		{"the record", func(w *world) { w.fail["record"] = errDaemon }, upTo(ordinary, "record the deploy")},
		{"no one Caddy to reload", func(w *world) { w.containers = []string{"a", "b"} }, upTo(ordinary, "record the deploy")},
		{"current cannot be read", func(w *world) { w.fail["read current"] = errDaemon }, upTo(ordinary, "record the deploy")},
		{"the copy of the set", func(w *world) { w.fail["copy"] = errDaemon }, upTo(ordinary, "copy the set")},
		{"current cannot be pointed", func(w *world) { w.fail["point"] = errDaemon }, upTo(ordinary, "point current")},
		{"the publish step", func(w *world) { w.jobs["publish"] = "failed" }, upTo(ordinary, "deploy publish")},
		{"the site", func(w *world) { w.fail["run"] = errDaemon }, upTo(ordinary, "ask the site")},
		{"no address to ask the site at", func(w *world) { w.siteAddress = "" }, upTo(ordinary, "deploy publish")},
		{"a rollback's publish step", func(w *world) {
			w.runs(9000)
			w.jobs["publish"] = "failed"
		}, upTo(rollback, "deploy publish")},
		{"a rollback's main stack", func(w *world) {
			w.runs(9000)
			w.services["backend"].states = []change{{0, "rollback_completed"}}
		}, upTo(rollback, "deploy main")},
	} {
		run(t, c.name, func(w *world) {
			// By the poller, so that no hold is among the steps.
			w.startedBy = environment.Automatic
			w.values["SITE_DEPLOYS"] = "poll"
			w.services["poller"].wanted = 1
			c.prepare(w)
		}, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			expect(t, w, c.want)
		})
	}
}

// Criterion 10.
func TestStoredValuesRefused(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(w *world)
		log     string
	}{
		{"none stored", func(w *world) { w.values = nil }, ""},
		{"a fault", func(w *world) { w.values["SITE_DEPLOYS"] = "sometimes" }, "SITE_DEPLOYS"},
		{"a lookup that fails", func(w *world) { w.fail["values"] = errDaemon }, errDaemon.Error()},
	} {
		run(t, c.name, c.prepare, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			expect(t, w, nil)
			if !strings.Contains(w.log.String(), c.log) {
				t.Errorf("the log does not say %q", c.log)
			}
		})
	}
}

// Criterion 11.
func TestLooksBeforeAnyChange(t *testing.T) {
	published := []string{
		"nommie-caddy:" + caddyTag, "nommie-frontend:" + tag, "nommie-deployer:" + tag, "nommie-backend:" + tag,
	}
	for _, local := range []bool{false, true} {
		name := "a public environment's images"
		if local {
			name = "local staging's images"
		}
		run(t, name, func(w *world) {
			if local {
				w.local()
				w.services["backend"].wanted = 1
			}
		}, func(t *testing.T, w *world, err error) {
			ok(t, err)
			var want []string
			for _, image := range published {
				want = append(want, w.image(image))
			}
			if local {
				want = append(want, "nommie-fakeidp:"+tag)
			}
			slices.Sort(want)
			got := slices.Sorted(slices.Values(w.lookedFor))
			if !slices.Equal(got, want) {
				t.Errorf("looked for %q, want %q", got, want)
			}
		})
	}

	run(t, "every fault at once", func(w *world) {
		w.first()
		w.fail["render main"] = &docker.Error{Command: "docker stack config", Code: 1, Message: "fault of main"}
		w.fail["render migrate"] = &docker.Error{Command: "docker stack config", Code: 1, Message: "fault of migrate"}
		w.fail["render publish"] = &docker.Error{Command: "docker stack config", Code: 1, Message: "fault of publish"}
		w.missing = []string{"db_password", "google_client_secret"}
		delete(w.images, prefix+"nommie-backend:"+tag)
		delete(w.images, prefix+"nommie-frontend:"+tag)
	}, func(t *testing.T, w *world, err error) {
		if err == nil {
			t.Errorf("the deploy succeeded")
		}
		expect(t, w, nil)
		for _, want := range []string{
			"fault of main", "fault of migrate", "fault of publish",
			"nommie-staging_db_password", "nommie-staging_google_client_secret",
			prefix + "nommie-backend:" + tag, prefix + "nommie-frontend:" + tag,
		} {
			if !strings.Contains(w.log.String(), want) {
				t.Errorf("the log does not name %q", want)
			}
		}
	})

	run(t, "lookups that fail are not things missing", func(w *world) {
		w.first()
		w.fail["secret ls"] = errDaemon
		w.fail["image ls"] = errDaemon
	}, func(t *testing.T, w *world, err error) {
		if err == nil {
			t.Errorf("the deploy succeeded")
		}
		expect(t, w, nil)
		log := w.log.String()
		if got := strings.Count(log, errDaemon.Error()); got != 2 {
			t.Errorf("the failed lookups are said %d times, want 2", got)
		}
		for _, never := range []string{"db_password", "nommie-backend:", "nommie-caddy:", "missing"} {
			if strings.Contains(log, never) {
				t.Errorf("the log says %q of a thing that could not be looked for", never)
			}
		}
	})
}

// Criterion 12, and the lookups that must not pass for "nothing runs".
func TestRefused(t *testing.T) {
	// A schema newer than both builds, which serves neither.
	unserved := func(w *world) {
		w.record = &schema.Record{
			Tag: "x", CommitTime: 9000, BoundaryTime: 8000, BoundaryName: "v2027.5.1", Reason: schema.Removal,
		}
	}
	running := func(w *world) string { return w.image("nommie-backend:" + oldTag) }
	target := func(w *world) string { return w.image("nommie-backend:" + tag) }
	for _, c := range []struct {
		name    string
		prepare func(w *world)
		// late says that the refusal comes once Postgres is up, so that a
		// first deploy has made a stack to take down.
		late bool
	}{
		{"no record in the target", func(w *world) { delete(w.images[target(w)], "nommie.serves-from") }, false},
		{"the target's labels cannot be read", func(w *world) { w.fail["image inspect "+target(w)] = errDaemon }, false},
		{"what runs cannot be asked", func(w *world) { w.fail["service ls"] = errDaemon }, false},
		{"what runs has no commit time", func(w *world) {
			w.running = &docker.Service{Image: running(w), Replicas: new(1)}
			w.images[running(w)] = map[string]string{}
		}, false},
		{"the labels of what runs cannot be read", func(w *world) {
			w.running = &docker.Service{Image: running(w), Replicas: new(1)}
			w.fail["image inspect "+running(w)] = errDaemon
		}, false},
		{"the schema record cannot be read", func(w *world) { w.fail["schema record"] = errDaemon }, true},
		{"the schema does not serve", unserved, true},
	} {
		run(t, c.name, c.prepare, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			want := []string(nil)
			if c.late {
				want = before[:3]
			}
			expect(t, w, want)
			if !slices.Equal(w.stacks, []string{"nommie-staging"}) {
				t.Errorf("the stacks are %q: the one that was there stays", w.stacks)
			}
		})
		// On a first deploy, a stack made for the check is taken down again.
		if !c.late {
			continue
		}
		run(t, c.name+", on a first deploy", func(w *world) { w.first(); c.prepare(w) }, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			expect(t, w, []string{
				"create network nommie-staging_edge of nommie-staging", "read range", "deploy first",
				"look at the services", "read the schema record", "remove stack nommie-staging",
			})
			if len(w.stacks) != 0 {
				t.Errorf("the stacks %q are left", w.stacks)
			}
		})
	}

	warned := &schema.Record{
		Tag: "x", CommitTime: 2500, BoundaryTime: 500, BoundaryName: "v2027.1.1", Reason: schema.Removal, TagsAsHeld: true,
	}
	run(t, "a warning is logged", func(w *world) { w.record = warned }, func(t *testing.T, w *world, err error) {
		ok(t, err)
		verdict := schema.Serves("staging", &schema.Backend{Tag: oldTag, CommitTime: 1000},
			schema.Record{Tag: tag, CommitTime: 2000, BoundaryTime: 500, BoundaryName: "v2027.1.1", Reason: schema.Removal}, warned)
		if len(verdict.Warnings) == 0 {
			t.Fatal("this record gives no warning")
		}
		for _, warning := range verdict.Warnings {
			if !strings.Contains(w.log.String(), warning) {
				t.Errorf("the log lacks the warning %q", warning)
			}
		}
	})
}

// Criterion 13.
func TestEdgeNetwork(t *testing.T) {
	after := func(d time.Duration, ranges ...string) func(time.Duration) []string {
		return func(since time.Duration) []string {
			if since < d {
				return nil
			}
			return ranges
		}
	}
	run(t, "a range that comes late", func(w *world) { w.ranges = after(8*time.Second, "10.9.0.0/24") },
		func(t *testing.T, w *world, err error) {
			ok(t, err)
			if got := w.vars["main"]["EDGE_SUBNET"]; got != "10.9.0.0/24" {
				t.Errorf("EDGE_SUBNET=%q", got)
			}
		})
	for _, c := range []struct {
		name        string
		ranges      func(time.Duration) []string
		least, most time.Duration
	}{
		{"no range", after(time.Hour, "10.9.0.0/24"), 10 * time.Second, 11 * time.Second},
		{"two ranges", after(0, "10.9.0.0/24", "10.8.0.0/24"), 0, 0},
	} {
		run(t, c.name, func(w *world) { w.ranges = c.ranges }, func(t *testing.T, w *world, err error) {
			if err == nil {
				t.Errorf("the deploy succeeded")
			}
			expect(t, w, []string{"read range"})
			if took := w.between("read range", ""); took < c.least || took > c.most {
				t.Errorf("gave up after %s", took)
			}
		})
	}
	// A lookup that fails is not a network that is missing. Over a running
	// stack, that would deploy a stack with no backend.
	for _, network := range []string{"nommie-staging_edge", "nommie-staging_default"} {
		run(t, "the lookup of "+network+" fails", func(w *world) { w.fail["network ls "+network] = errDaemon },
			func(t *testing.T, w *world, err error) {
				if err == nil {
					t.Errorf("the deploy succeeded")
				}
				for _, event := range w.did {
					if strings.HasPrefix(event, "create") || strings.HasPrefix(event, "deploy") {
						t.Errorf("changed: %s", event)
					}
				}
				if !strings.Contains(w.log.String(), errDaemon.Error()) {
					t.Errorf("the log does not say why")
				}
			})
	}
}

// One question about Postgres that Docker does not answer does not end a deploy.
func TestPostgresIsAskedAboutAgain(t *testing.T) {
	run(t, "after a minute", func(w *world) { w.first(); w.servicesDown = time.Minute },
		func(t *testing.T, _ *world, err error) { ok(t, err) })
}

// Criterion 21.
func TestAsksTheSite(t *testing.T) {
	run(t, "from a container on the host's network", nil, func(t *testing.T, w *world, err error) {
		ok(t, err)
		args := strings.Join(w.siteArgs, " ")
		for _, want := range []string{"--rm", "--network host", "--pull never", "--name "} {
			if !strings.Contains(args, want) {
				t.Errorf("docker run %s lacks %q", args, want)
			}
		}
		end := " " + prefix + "nommie-deployer:" + tag + " ask-site https://nommie.example.com"
		if !strings.HasSuffix(args, end) {
			t.Errorf("docker run %s does not end %q", args, end)
		}
	})

	t.Run("a signal removes the container", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			w.siteHangs = true
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(time.Minute, cancel)
			if err := w.deploy().Run(ctx); err == nil {
				t.Errorf("the deploy succeeded")
			}
			i := slices.Index(w.siteArgs, "--name")
			if i < 0 || !slices.Equal(w.removed, []string{w.siteArgs[i+1]}) {
				t.Errorf("removed %q, of docker run %q", w.removed, w.siteArgs)
			}
		})
	})
}

// A signal ends a wait at once, and nothing after it runs or holds.
func TestSignalDuringAWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.services["backend"].tasks = []task{}
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		time.AfterFunc(30*time.Second, cancel)
		if err := w.deploy().Run(ctx); err == nil {
			t.Errorf("the deploy succeeded")
		}
		if took := time.Since(start); took > 31*time.Second {
			t.Errorf("the deploy went on for %s", took)
		}
		expect(t, w, steps(before, []string{"deploy main"}))
	})
}
