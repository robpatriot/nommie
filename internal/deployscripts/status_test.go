package deployscripts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// statusWant is what deploy/scripts/status prints, line by line.
type statusWant struct {
	environment, running, version, lastDeployed, schema, held, polling, highest string
	last, result, registry, backends, secrets, values                           string
	// site is the SITE_ rows, each ending in a newline.
	site string
}

func (w statusWant) String() string {
	// The example stores one backend: with a service that wants another
	// number, or one that cannot be read, its row has an arrow.
	if w.backends != "1" && w.backends != "-" {
		w.site = strings.Replace(w.site, "SITE_BACKENDS: 1\n", "SITE_BACKENDS: "+w.backends+" -> 1\n", 1)
	}
	return fmt.Sprintf("environment: %s\nrunning: %s\nversion: %s\nlast deployed: %s\nschema: %s\nheld: %s\npolling: %s\nhighest: %s\nlast automatic: %s\nlast automatic result: %s\nregistry: %s\nbackends: %s\nsecrets: %s\nvalues: %s\n%s",
		w.environment, w.running, w.version, w.lastDeployed, w.schema, w.held, w.polling, w.highest, w.last, w.result,
		w.registry, w.backends, w.secrets, w.values, w.site)
}

// siteRows is the SITE_ rows of the example's values, in its order, with
// these values in place of the example's; the allowlist as a count alone.
// The stage's stack.public.yaml passes nothing, so no row has an arrow here;
// statusWant.String adds that of SITE_BACKENDS.
func siteRows(tb testing.TB, overrides map[string]string) string {
	tb.Helper()
	var out strings.Builder
	for _, name := range exampleVariables(tb) {
		if !strings.HasPrefix(name, "SITE_") {
			continue
		}
		value := exampleValues(tb)[name]
		if name == "SITE_ALLOWED_EMAILS" {
			value = "2 entries"
		}
		if o, ok := overrides[name]; ok {
			value = o
		}
		out.WriteString(name + ": " + value + "\n")
	}
	return out.String()
}

// exampleValues are the NAME=value lines of the example.
func exampleValues(tb testing.TB) map[string]string {
	tb.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(readExample(tb), "\n") {
		if name, value, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") && name != "" {
			out[name] = value
		}
	}
	return out
}

// statusStage is a poll stage with the values stored (SITE_ACCEPTS releases)
// and a poller of one replica running.
func newStatusStage(t *testing.T) *pollStage {
	t.Helper()
	p := newPollStage(t)
	p.storeAccepts("releases")
	p.poller(1, 1)
	return p
}

func (p *pollStage) storeAccepts(accepts string) {
	p.tb.Helper()
	p.eng.addConfig(valuesConfig(plEnv), withLine(p.example(), "SITE_ACCEPTS", "SITE_ACCEPTS="+accepts))
}

func (p *pollStage) poller(replicas, running int) {
	p.tb.Helper()
	p.eng.setService(plPoller, service{Replicas: replicas, Running: running})
}

func (p *pollStage) status() result {
	p.tb.Helper()
	return p.run("", "status", plEnv)
}

// labelledBackend keeps the backend service with exactly these labels, K=V.
func (p *pollStage) labelledBackend(labels ...string) {
	p.tb.Helper()
	p.eng.setService(plBackend, service{
		Image: p.prefix + "nommie-backend:run0", Labels: labels, Replicas: 1, Running: 1,
	})
}

// baseWant is the stage as newStatusStage makes it: the backend has two
// replicas, and the empty stack files name no secret and pass no value.
func baseWant(p *pollStage) statusWant {
	return statusWant{
		environment: plEnv, running: "run0", version: "unknown", lastDeployed: "none", schema: "none", held: "no", polling: "on",
		highest: "v2027.3.1", last: "none", result: "-",
		registry: strings.TrimSuffix(p.prefix, "/"), backends: "2", secrets: "all present", values: "stored",
		site: siteRows(p.tb, nil),
	}
}

// Criterion 27: the lines, in order.
func TestStatusLines(t *testing.T) {
	t.Parallel()
	const at = "2027-03-01T10:20:30Z"
	digest := "@sha256:" + strings.Repeat("a", 64)
	cases := []struct {
		name  string
		setup func(p *pollStage)
		want  func(w *statusWant)
	}{
		{"a quiet environment", func(p *pollStage) {}, func(w *statusWant) {}},
		{"the backend's image has a digest", func(p *pollStage) {
			p.eng.setService(plBackend, service{
				Image: p.prefix + "nommie-backend:run0" + digest, Labels: []string{"nommie.started-by=automatic"}, Replicas: 1, Running: 1,
			})
		}, func(w *statusWant) { w.backends = "1" }},
		{"held by a person", func(p *pollStage) { p.backend("run0", "manual", 1) }, func(w *statusWant) { w.held, w.backends = "yes", "1" }},
		{"held, with no label", func(p *pollStage) { p.backend("run0", "", 1) }, func(w *statusWant) { w.held, w.backends = "yes", "1" }},
		{"no backend", func(p *pollStage) {
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.removeService(plBackend)
		}, func(w *statusWant) {
			w.running, w.version, w.schema, w.held, w.registry, w.backends = "nothing", "-", "-", "-", "-", "-"
		}},
		{"the backend has a version label", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.3.1")
		}, func(w *statusWant) { w.version, w.backends = "v2027.3.1", "1" }},
		{"the version label of a candidate", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.3.2-rc.1")
		}, func(w *statusWant) { w.version, w.backends = "v2027.3.2-rc.1", "1" }},
		{"the version label is none", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=none")
		}, func(w *statusWant) { w.version, w.backends = "none", "1" }},
		{"the version label is unknown", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=unknown")
		}, func(w *statusWant) { w.version, w.backends = "unknown", "1" }},
		{"a version label and a hold", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=manual", "nommie.version=v2027.3.1")
		}, func(w *statusWant) { w.version, w.held, w.backends = "v2027.3.1", "yes", "1" }},
		{"a version label and no started-by label", func(p *pollStage) {
			p.labelledBackend("nommie.version=v2027.3.1")
		}, func(w *statusWant) { w.version, w.held, w.backends = "v2027.3.1", "yes", "1" }},
		{"a version label and the registry's list cannot be read", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.3.1")
			p.reg.failPage(1, 500)
		}, func(w *statusWant) { w.version, w.highest, w.backends = "v2027.3.1", "unknown", "1" }},
		{"Docker cannot inspect the backend", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.3.1")
			p.eng.set("DOCKER_FAIL", "service:inspect")
		}, func(w *statusWant) {
			w.running, w.version, w.held, w.registry, w.backends = "unknown", "unknown", "unknown", "unknown", "unknown"
		}},
		{"Docker cannot list services", func(p *pollStage) {
			p.labelledBackend("nommie.started-by=automatic", "nommie.version=v2027.3.1")
			p.eng.set("DOCKER_FAIL", "service:ls")
		}, func(w *statusWant) {
			w.running, w.version, w.schema, w.held, w.polling = "unknown", "unknown", "unknown", "unknown", "unknown"
			w.registry, w.backends = "unknown", "unknown"
		}},
		{"the poller wants none", func(p *pollStage) { p.poller(0, 0) }, func(w *statusWant) { w.polling = "off" }},
		{"no poller service", func(p *pollStage) {
			p.eng.set("DOCKER_SERVICES", "kept")
			p.eng.removeService(plPoller)
		}, func(w *statusWant) { w.polling = "off" }},
		{"the poller wants one and has none", func(p *pollStage) { p.poller(1, 0) }, func(w *statusWant) { w.polling = "not running" }},
		{"candidates accepted", func(p *pollStage) { p.storeAccepts("candidates") }, func(w *statusWant) {
			w.highest = "v2027.3.2-rc.1"
			w.site = siteRows(t, map[string]string{"SITE_ACCEPTS": "candidates"})
		}},
		{"the registry's list cannot be read", func(p *pollStage) { p.reg.failPage(1, 500) }, func(w *statusWant) { w.highest = "unknown" }},
		{"no version accepted", func(p *pollStage) { p.listing("latest", "v2027.3", "v2027.3.1-rc.1") }, func(w *statusWant) { w.highest = "none" }},
		{"a record and a container running", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
			p.eng.addContainer(plContainer, container{Status: "running", Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) { w.last, w.result = "v2027.2.1 at "+at, "running" }},
		{"a record and a container that succeeded", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) { w.last, w.result = "v2027.2.1 at "+at, "succeeded" }},
		{"a record and a container that failed", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: 3, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) { w.last, w.result = "v2027.2.1 at "+at, "failed, exit 3" }},
		{"a record and a container never started", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
			p.eng.addContainer(plContainer, container{Status: "created", Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) { w.last, w.result = "v2027.2.1 at "+at, "not started" }},
		{"a record and no container", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.2.1\n")
		}, func(w *statusWant) { w.last, w.result = "v2027.2.1 at "+at, "unknown" }},
		{"a record and a container of another version", func(p *pollStage) {
			p.eng.addConfig(plRecord, at+" v2027.3.1\n")
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) { w.last, w.result = "v2027.3.1 at "+at, "unknown" }},
		{"a container and no record", func(p *pollStage) {
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: 0, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
		}, func(w *statusWant) {}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newStatusStage(t)
			c.setup(p)
			want := baseWant(p)
			c.want(&want)
			res := p.status()
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if res.stdout != want.String() {
				t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
			}
			// Criterion 30: only inspections and listings.
			p.wantOnlyLooked(t)
		})
	}
}

// Criteria 1 and 5: with nothing stored, highest is unknown, values says none
// stored and no SITE_ row appears.
func TestStatusWithNoValuesStored(t *testing.T) {
	t.Parallel()
	p := newPollStage(t)
	p.poller(1, 1)
	res := p.status()
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	want := baseWant(p)
	want.highest, want.values, want.site = "unknown", "none stored", ""
	if res.stdout != want.String() {
		t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
	}
	p.wantOnlyLooked(t)
}

// Criterion 28: a failed last automatic deploy says how to read its log.
func TestStatusSaysHowToReadAFailedDeploy(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	p.eng.addConfig(plRecord, "2027-03-01T10:20:30Z v2027.2.1\n")
	p.eng.addContainer(plContainer, container{Status: "exited", Exit: 1, Labels: []string{"nommie.automatic-deploy=v2027.2.1"}})
	res := p.status()
	if res.code != 0 {
		t.Fatalf("exit %d; want 0", res.code)
	}
	if want := "docker logs " + plContainer; !strings.Contains(res.stderr, want) {
		t.Errorf("stderr %q does not say %q", res.stderr, want)
	}
	if strings.Contains(res.stdout, "docker logs") {
		t.Errorf("stdout %q holds the command; want it on standard error", res.stdout)
	}
}

// Criterion 29: local staging has no registry and no values.
func TestStatusForLocal(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	p.eng.set("DOCKER_SERVICES", "kept")
	p.eng.setService("nommie-local_backend", service{
		Image: "nommie-backend:run0", Labels: []string{"nommie.started-by=manual", "nommie.version=v2027.3.1"}, Replicas: 1, Running: 1,
	})
	p.eng.setService("nommie-local_poller", service{Replicas: 0, Running: 0})
	res := p.run("", "status", "local")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	want := statusWant{
		environment: "local", running: "run0", version: "v2027.3.1", lastDeployed: "none", schema: "none", held: "yes", polling: "off", highest: "-", last: "none", result: "-",
		registry: "none", backends: "1", secrets: "all present", values: "-",
	}
	if res.stdout != want.String() {
		t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
	}
	if n := p.reg.asked(); n != 0 {
		t.Errorf("the registry was asked %d times; want never", n)
	}
	p.wantOnlyLooked(t)
}

// Criterion 30: nothing is taken or changed: the calls are inspections and
// listings.
func (p *pollStage) wantOnlyLooked(t *testing.T) {
	t.Helper()
	for _, call := range p.eng.calls("") {
		f := strings.Fields(call)
		if len(f) == 0 {
			continue
		}
		looked := len(f) >= 2 && slices.Contains([]string{"inspect", "ls", "services", "ps"}, f[1]) ||
			len(f) >= 1 && (f[0] == "ps" || f[0] == "inspect") ||
			strings.HasPrefix(call, "exec -i postgres-container")
		if !looked {
			t.Errorf("docker call %q is neither an inspection nor a listing", call)
		}
	}
	// The stand-in tells a read of the schema record from anything else sent
	// to psql.
	if calls := p.eng.psqlCalls(); len(calls) != 0 {
		t.Errorf("psql was sent %v; want the schema record read alone", calls)
	}
}

func TestStatusUsage(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	for _, args := range [][]string{nil, {plEnv, "extra"}} {
		if res := p.run("", "status", args...); res.code != 2 {
			t.Errorf("args %q: exit %d; want 2", args, res.code)
		}
	}
}
