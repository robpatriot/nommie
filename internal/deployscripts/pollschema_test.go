package deployscripts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// The poller and the schema: which versions a look considers, which of them it
// deploys, and what it says and pulls while nothing changes.
//
// Commit times are small numbers. The schema of a build serves a backend whose
// commit time is at or after the build's boundary; the build that counts is the
// newer of the target and the database's schema record, the target when there
// is no record or the two are equal.

const psEnvImage = "nommie-backend:"

// psStage is a pollStage whose images carry commit times and schema records.
type psStage struct {
	*pollStage
	times    map[string]string
	serves   map[string]string
	versions []string
	labels   []string // of the backend service, as last set
}

// psNew returns a stage whose backend runs the commit run0, of commit time
// 1000, deployed automatically under the name given (none when empty), and
// whose registry lists no version.
func psNew(t *testing.T, name string) *psStage {
	t.Helper()
	p := &psStage{pollStage: newPollStage(t)}
	p.psReset()
	p.psRun("run0", name, 1000)
	return p
}

// psReset forgets every version and image setting.
func (p *psStage) psReset() {
	p.times, p.serves = map[string]string{}, map[string]string{}
	p.versions = nil
	p.built = map[string]string{}
	p.listing("latest")
}

func psPairs(m map[string]string) string {
	var out []string
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// psImage sets the commit time of an image; a negative one is none.
func (p *psStage) psImage(image string, at int) {
	p.times[image] = ""
	if at >= 0 {
		p.times[image] = fmt.Sprint(at)
	}
	p.eng.set("DOCKER_TIMES", psPairs(p.times))
}

// psRun makes the backend run the commit, of the commit time, deployed
// automatically under the name, with two replicas.
func (p *psStage) psRun(commit, name string, at int) {
	p.psRunReplicas(commit, name, at, 2)
}

func (p *psStage) psRunReplicas(commit, name string, at, replicas int) {
	p.tb.Helper()
	p.labels = []string{"nommie.started-by=automatic"}
	if name != "" {
		p.labels = append(p.labels, "nommie.version="+name)
	}
	image := p.prefix + psEnvImage + commit
	p.psImage(image, at)
	p.eng.setService(plBackend, service{Image: image, Labels: p.labels, Replicas: replicas, Running: replicas})
}

func psCommit(version string) string { return "c-" + version }

// psVersion makes a version's images: built from a commit of its own, of the
// commit time, with a record of the boundary and reason. It is not listed.
func (p *psStage) psVersion(version string, at, boundary int, reason string) {
	image := p.deployer(version)
	p.builtFrom(version, psCommit(version))
	p.psImage(image, at)
	p.serves[image] = fmt.Sprintf("%d,v2027.1.1,%s", boundary, reason)
	p.eng.set("DOCKER_SERVES", psPairs(p.serves))
}

// psList lists exactly these versions in the registry.
func (p *psStage) psList(versions ...string) {
	p.versions = versions
	p.listing(append([]string{"latest"}, versions...)...)
}

// psAdd makes a version and lists it.
func (p *psStage) psAdd(version string, at, boundary int, reason string) {
	p.psVersion(version, at, boundary, reason)
	p.psList(append(p.versions, version)...)
}

func psSchemaRow(at, boundary int, reason string) string {
	return fmt.Sprintf("schemabuild %d %d v2027.1.1 %s no", at, boundary, reason)
}

// psSchema sets the database's schema record.
func (p *psStage) psSchema(at, boundary int, reason string) {
	p.eng.set("DOCKER_SCHEMA_RECORD", psSchemaRow(at, boundary, reason))
}

func (p *psStage) psRecord(version string) {
	p.tb.Helper()
	p.eng.addConfig(plRecord, "2027-02-01T00:00:00Z "+version+"\n")
}

func (p *psStage) psPulled(version string) bool {
	for _, c := range p.eng.calls("pull ") {
		if strings.HasSuffix(c, " "+p.deployer(version)) {
			return true
		}
	}
	return false
}

func (p *psStage) psNeverPulled(t *testing.T, versions ...string) {
	t.Helper()
	for _, v := range versions {
		if p.psPulled(v) {
			t.Errorf("the deployer of %s was pulled; want it not considered (pulls %v)", v, p.eng.calls("pull "))
		}
	}
}

// psDeployed says why the look did not deploy the version, or nothing when it
// did.
func (p *psStage) psDeployed(before pollState, res result, version string) string {
	p.tb.Helper()
	if res.code != 0 {
		return fmt.Sprintf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	after := p.state()
	if after.starts != before.starts+1 {
		return fmt.Sprintf("%d deploys started, want 1; log %q", after.starts-before.starts, res.stderr)
	}
	c, ok := p.eng.containerOf(plContainer)
	if !ok || c.Status != "running" || !strings.HasSuffix(c.Args, " "+p.deployer(version)+" up "+plEnv) {
		return fmt.Sprintf("container %+v (kept %v); want a running deploy of %s; log %q", c, ok, version, res.stderr)
	}
	if m := recordPattern.FindStringSubmatch(after.record); m == nil || m[2] != version {
		return fmt.Sprintf("record %q; want it to name %s", after.record, version)
	}
	if got := p.eng.labels(plBackend); !slices.Equal(got, p.labels) {
		return fmt.Sprintf("backend labels %v; want %v unchanged", got, p.labels)
	}
	return ""
}

func (p *psStage) psWantDeployed(t *testing.T, before pollState, res result, version string, phrases ...string) {
	t.Helper()
	if why := p.psDeployed(before, res, version); why != "" {
		t.Fatal(why)
	}
	for _, phrase := range append(phrases, version) {
		if !strings.Contains(res.stderr, phrase) {
			t.Errorf("log %q does not hold %q", res.stderr, phrase)
		}
	}
}

func (p *psStage) psWantNothing(t *testing.T, before pollState, res result, phrases ...string) {
	t.Helper()
	if res.code != 0 {
		t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	if after := p.state(); after != before {
		t.Errorf("state after the look %+v; want %+v: it started or recorded something (log %q)", after, before, res.stderr)
	}
	for _, phrase := range phrases {
		if !strings.Contains(res.stderr, phrase) {
			t.Errorf("log %q does not hold %q", res.stderr, phrase)
		}
	}
}

// psEnd ends the deploy's container, as a deploy that finished does.
func (p *psStage) psEnd(exit int) {
	p.tb.Helper()
	c, ok := p.eng.containerOf(plContainer)
	if !ok {
		p.tb.Fatal("there is no deploy container to end")
	}
	c.Status, c.Exit = "exited", exit
	p.eng.addContainer(plContainer, c)
}

// psChain makes a registry of three versions above the running v2027.1.1
// (commit time 1000), each serving the one before it alone: v2027.2.1 (2000)
// back to 500, v2027.3.1 (3000) back to 1500 and v2027.4.1 (4000) back to
// 2500.
func psChain(t *testing.T) *psStage {
	t.Helper()
	p := psNew(t, "v2027.1.1")
	p.psAdd("v2027.2.1", 2000, 500, "removal")
	p.psAdd("v2027.3.1", 3000, 1500, "removal")
	p.psAdd("v2027.4.1", 4000, 2500, "removal")
	p.psSchema(1000, 0, "history")
	return p
}

// Criteria 15 and 16: the refused are passed over for the newest allowed, are
// not recorded, and are considered again, one step a look.
func TestPollSchemaStepsToTheNewestItCanReach(t *testing.T) {
	t.Parallel()
	p := psChain(t)

	before := p.state()
	p.psWantDeployed(t, before, p.look("releases"), "v2027.2.1", "v2027.4.1", "v2027.3.1", "removal")

	// The deploy ends: the environment runs v2027.2.1 and its schema.
	p.psEnd(0)
	p.psRun(psCommit("v2027.2.1"), "v2027.2.1", 2000)
	p.psSchema(2000, 500, "removal")
	before = p.state()
	p.psWantDeployed(t, before, p.look("releases"), "v2027.3.1", "v2027.4.1", "removal")

	p.psEnd(0)
	p.psRun(psCommit("v2027.3.1"), "v2027.3.1", 3000)
	p.psSchema(3000, 1500, "removal")
	before = p.state()
	p.psWantDeployed(t, before, p.look("releases"), "v2027.4.1")
}

// Criterion 15: a version recorded as started is never tried again, whether its
// deploy failed or not, and nothing below it is tried either.
func TestPollSchemaNeverGoesBackToTheRecorded(t *testing.T) {
	t.Parallel()
	for _, exit := range []int{0, 1} {
		t.Run(fmt.Sprintf("exit %d", exit), func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.1.1")
			p.psAdd("v2027.2.1", 2000, 500, "removal")
			p.psAdd("v2027.3.1", 3000, 500, "removal")
			p.psAdd("v2027.4.1", 4000, 2500, "limit")
			p.psRecord("v2027.3.1")
			p.eng.addContainer(plContainer, container{Status: "exited", Exit: exit, Labels: []string{"nommie.automatic-deploy=v2027.3.1"}})
			before := p.state()
			p.psWantNothing(t, before, p.look("releases"), "v2027.4.1", "limit")
			p.psNeverPulled(t, "v2027.3.1", "v2027.2.1")
		})
	}
}

// Criterion 15: a version at or below the running version's name is not
// considered, even when it is above the recorded one.
func TestPollSchemaNeverGoesBackToTheRunningName(t *testing.T) {
	t.Parallel()
	p := psNew(t, "v2027.3.1")
	p.psAdd("v2027.2.1", 2000, 500, "removal")
	p.psAdd("v2027.3.1", 3000, 500, "removal")
	p.psAdd("v2027.4.1", 4000, 2500, "removal")
	p.psRecord("v2027.1.1")
	before := p.state()
	p.psWantNothing(t, before, p.look("releases"), "v2027.4.1", "removal")
	p.psNeverPulled(t, "v2027.3.1", "v2027.2.1")
}

// Criterion 15: when the running name is not a version, the versions above the
// recorded one alone are considered.
func TestPollSchemaAboveTheRecordedWhenTheNameIsNoVersion(t *testing.T) {
	t.Parallel()
	for label, name := range map[string]string{"no label": "", "a commit": "0123456789abcdef0123456789abcdef01234567"} {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, name)
			p.psAdd("v2027.2.1", 2000, 500, "removal")
			p.psAdd("v2027.3.1", 3000, 500, "removal")
			p.psAdd("v2027.4.1", 4000, 2500, "removal")
			p.psRecord("v2027.2.1")
			before := p.state()
			p.psWantDeployed(t, before, p.look("releases"), "v2027.3.1", "v2027.4.1")
			p.psNeverPulled(t, "v2027.2.1")
		})
	}
}

// Criterion 15: with neither a running version's name nor a record, the highest
// alone is considered.
func TestPollSchemaTheHighestAloneWithNeither(t *testing.T) {
	t.Parallel()
	p := psNew(t, "")
	p.psAdd("v2027.3.1", 3000, 500, "removal")
	p.psAdd("v2027.4.1", 4000, 2500, "removal")
	before := p.state()
	p.psWantNothing(t, before, p.look("releases"), "v2027.4.1", "removal")
	p.psNeverPulled(t, "v2027.3.1")
}

// Criteria 15 and 16: a version built from the running commit ends the search,
// so nothing below it is deployed.
func TestPollSchemaStopsAtTheRunningCommit(t *testing.T) {
	t.Parallel()
	p := psChain(t)
	p.builtFrom("v2027.3.1", "run0")
	before := p.state()
	p.psWantNothing(t, before, p.look("releases"), "v2027.4.1", "removal")
	p.psNeverPulled(t, "v2027.2.1")
}

// Criterion 16: no allowed version: nothing is started, and the log names what
// was refused and why.
func TestPollSchemaNoAllowedVersion(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"removal", "limit", "first-migration"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.1.1")
			p.psAdd("v2027.2.1", 2000, 1500, reason)
			p.psAdd("v2027.3.1", 3000, 2500, reason)
			before := p.state()
			p.psWantNothing(t, before, p.look("releases"), "v2027.3.1", "v2027.2.1", reason, "person")
		})
	}
}

// Criteria 8 and 15: a version whose image carries no record is refused and
// passed over.
func TestPollSchemaPassesOverAnImageWithNoRecord(t *testing.T) {
	t.Parallel()
	for name, strip := range map[string]func(p *psStage, image string){
		"no boundary": func(p *psStage, image string) {
			p.serves[image] = ""
			p.eng.set("DOCKER_SERVES", psPairs(p.serves))
		},
		"no commit time": func(p *psStage, image string) { p.psImage(image, -1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.1.1")
			p.psAdd("v2027.2.1", 2000, 500, "removal")
			p.psAdd("v2027.3.1", 3000, 500, "removal")
			strip(p, p.deployer("v2027.3.1"))
			before := p.state()
			p.psWantDeployed(t, before, p.look("releases"), "v2027.2.1", "v2027.3.1", "record")
		})
	}
}

// Criteria 8 and 15: nothing is started while the schema record cannot be read,
// or the running image carries no commit time; the next look that can, deploys.
func TestPollSchemaStartsNothingWhatItCannotJudge(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		broken, mended func(p *psStage)
	}{
		"psql fails": {
			func(p *psStage) { p.eng.set("DOCKER_SCHEMA_RECORD_FAIL", "psql: connection refused") },
			func(p *psStage) { p.eng.set("DOCKER_SCHEMA_RECORD_FAIL", "") },
		},
		"no Postgres container": {
			func(p *psStage) { p.eng.set("DOCKER_POSTGRES_CONTAINERS", "0") },
			func(p *psStage) { p.eng.set("DOCKER_POSTGRES_CONTAINERS", "1") },
		},
		"the running image has no commit time": {
			func(p *psStage) { p.psImage(p.prefix+psEnvImage+"run0", -1) },
			func(p *psStage) { p.psImage(p.prefix+psEnvImage+"run0", 1000) },
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.1.1")
			p.psAdd("v2027.2.1", 2000, 500, "removal")
			c.broken(p)
			before := p.state()
			res := p.look("releases")
			p.psWantNothing(t, before, res)
			if res.stderr == "" {
				t.Error("nothing was logged")
			}
			c.mended(p)
			p.psWantDeployed(t, before, p.look("releases"), "v2027.2.1")
		})
	}
}

// Criteria 7 and 8 with the plan's note: a backend service with no replica
// counts as nothing running, so its image needs no commit time, as for a
// deploy.
func TestPollSchemaNoReplicaNeedsNoCommitTime(t *testing.T) {
	t.Parallel()
	p := psNew(t, "v2027.1.1")
	p.psRunReplicas("run0", "v2027.1.1", -1, 0)
	p.psAdd("v2027.2.1", 2000, 1500, "removal")
	before := p.state()
	res := p.look("releases")
	p.psWantDeployed(t, before, res, "v2027.2.1")
	// A deploy given the service's own number would leave the site with none.
	if c, _ := p.eng.containerOf(plContainer); !strings.Contains(c.Args, "BACKEND_REPLICAS=1 ") {
		t.Errorf("created with %q; want one backend", c.Args)
	}
}

// Criterion 7, as the poller applies it, at its edges.
func TestPollSchemaTheRule(t *testing.T) {
	t.Parallel()
	// The backend runs a commit of time 1000; the target is v2027.2.1.
	cases := []struct {
		name             string
		at, boundary     int
		hAt, hBoundary   int // no schema record when hAt is 0
		replicas         int
		allowed          bool
		reasonWhenRefuse string
	}{
		{name: "the running commit time is the boundary", at: 2000, boundary: 1000, replicas: 2, allowed: true},
		{name: "the running commit is just before the boundary", at: 2000, boundary: 1001, replicas: 2},
		{name: "no backend replica is nothing running", at: 2000, boundary: 1001, replicas: 0, allowed: true},
		{name: "a newer record serves the target and the running", at: 1500, boundary: 0, hAt: 3000, hBoundary: 1000, replicas: 2, allowed: true},
		{name: "a newer record does not serve the target", at: 500, boundary: 0, hAt: 3000, hBoundary: 800, replicas: 2},
		{name: "a newer record does not serve the running", at: 2000, boundary: 0, hAt: 3000, hBoundary: 1500, replicas: 2},
		{name: "an older record does not count", at: 2000, boundary: 500, hAt: 1900, hBoundary: 1800, replicas: 2, allowed: true},
		{name: "of equal times the target counts", at: 2000, boundary: 500, hAt: 2000, hBoundary: 1800, replicas: 2, allowed: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.1.1")
			p.psRunReplicas("run0", "v2027.1.1", 1000, c.replicas)
			p.psAdd("v2027.2.1", c.at, c.boundary, "removal")
			if c.hAt != 0 {
				p.psSchema(c.hAt, c.hBoundary, "removal")
			}
			before := p.state()
			res := p.look("releases")
			if c.allowed {
				p.psWantDeployed(t, before, res, "v2027.2.1")
			} else {
				p.psWantNothing(t, before, res, "v2027.2.1", "removal")
			}
		})
	}
}

// Criterion 15: a rollback, a high version on an old commit, is deployed when
// the schema serves it, and passed over for nothing lower when it does not.
func TestPollSchemaRollbackVersion(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		boundary int
		allowed  bool
	}{
		"the schema serves it":         {800, true},
		"the schema does not serve it": {1500, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, "v2027.2.1")
			p.psRun(psCommit("v2027.2.1"), "v2027.2.1", 2000)
			p.psVersion("v2027.2.1", 2000, c.boundary, "removal")
			p.psList("v2027.2.1")
			p.psAdd("v2027.3.1", 1000, 0, "history")
			p.psSchema(2000, c.boundary, "removal")
			before := p.state()
			res := p.look("releases")
			if c.allowed {
				p.psWantDeployed(t, before, res, "v2027.3.1")
			} else {
				p.psWantNothing(t, before, res, "v2027.3.1", "removal")
			}
		})
	}
}

// Criterion 15: the accepted versions, in descending version order.
func TestPollSchemaCandidatesAndReleases(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ accepts, running, want string }{
		"releases pass candidates over":         {"releases", "v2027.1.1", "v2027.9.1"},
		"candidates take the next candidate":    {"candidates", "v2027.1.1", "v2027.10.1-rc.2"},
		"a candidate runs, and is not repeated": {"candidates", "v2027.10.1-rc.1", "v2027.10.1-rc.2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := psNew(t, c.running)
			p.psAdd("v2027.9.1", 2000, 500, "removal")
			p.psAdd("v2027.10.1-rc.1", 2100, 500, "removal")
			p.psAdd("v2027.10.1-rc.2", 2200, 500, "removal")
			p.psAdd("v2027.10.1", 3000, 2500, "removal")
			before := p.state()
			p.psWantDeployed(t, before, p.look(c.accepts), c.want, "v2027.10.1", "removal")
		})
	}
}

// Criteria 7 and 15: whatever the records, a look deploys the highest version
// above the running one whose schema, or the database's newer one, serves it
// and the running backend; and nothing when there is none.
func TestPollSchemaDeploysTheHighestAllowed(t *testing.T) {
	t.Parallel()
	p := psNew(t, "v2027.1.1")
	rapid.Check(t, func(rt *rapid.T) {
		p.eng.fresh()
		p.psReset()
		at := rapid.IntRange(1, 6)
		running := at.Draw(rt, "running")
		p.psRun("run0", "v2027.1.1", running)

		hAt, hBoundary := 0, 0
		if rapid.Bool().Draw(rt, "has a schema record") {
			hAt = at.Draw(rt, "record time")
			hBoundary = rapid.IntRange(0, hAt).Draw(rt, "record boundary")
			p.psSchema(hAt, hBoundary, "removal")
		}

		want, records := "", []string{}
		n := rapid.IntRange(1, 3).Draw(rt, "versions")
		for i := range n {
			// Months 9 to 11, so that the order is not that of the text.
			version := fmt.Sprintf("v2027.%d.1", 9+i)
			target := at.Draw(rt, "target time")
			boundary := rapid.IntRange(0, target).Draw(rt, "target boundary")
			p.psAdd(version, target, boundary, "removal")
			records = append(records, fmt.Sprintf("%s time %d boundary %d", version, target, boundary))

			counts := boundary
			if hAt > target {
				counts = hBoundary
			}
			if target >= counts && running >= counts {
				want = version // the versions rise, so the last is the highest
			}
		}

		before := p.state()
		res := p.look("releases")
		input := fmt.Sprintf("running %d, record %d back to %d, versions %v", running, hAt, hBoundary, records)
		if want != "" {
			if why := p.psDeployed(before, res, want); why != "" {
				rt.Fatalf("%s: %s", input, why)
			}
			return
		}
		if after := p.state(); res.code != 0 || after != before {
			rt.Fatalf("%s: exit %d, state %+v, want %+v with nothing started; log %q", input, res.code, after, before, res.stderr)
		}
	})
}

// psLooks waits for n more looks of a looping poller.
func (p *psStage) psLooks(t *testing.T, b *background, n int) {
	t.Helper()
	want := p.backendListings() + n
	if !waitFor(20*time.Second, func() bool { return p.backendListings() >= want }) {
		t.Fatalf("the poller stopped looking; log %q", b.log())
	}
}

func psLinesHolding(log, phrase string) int {
	n := 0
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, phrase) {
			n++
		}
	}
	return n
}

func (p *psStage) psAwaitDeploy(t *testing.T, b *background, version string) {
	t.Helper()
	ok := waitFor(20*time.Second, func() bool { return len(p.eng.calls("start ")) >= 1 })
	record, _ := p.eng.config(plRecord)
	if !ok || !strings.Contains(record, " "+version+"\n") {
		t.Fatalf("no deploy of %s (record %q); log %q", version, record, b.log())
	}
}

// psWaiting is a looping poller whose every version above the running one is
// refused, once it has looked several times.
func psWaiting(t *testing.T, extra ...string) (*psStage, *background) {
	t.Helper()
	p := psNew(t, "v2027.1.1")
	p.psAdd("v2027.2.1", 2000, 1500, "removal")
	p.psAdd("v2027.3.1", 3000, 2500, "removal")
	// Not listed yet: it serves what runs.
	p.psVersion("v2027.4.1", 4000, 500, "removal")
	// The settings are fixed once the poller runs, so the commit a test may
	// move the backend to is given its time now.
	p.psImage(p.prefix+psEnvImage+"run9", 1800)
	b := p.startPoll(t, append([]string{"ACCEPTS=releases", "POLL_INTERVAL=1"}, extra...)...)
	p.psLooks(t, b, 1)
	if !waitFor(20*time.Second, func() bool { return strings.Contains(b.log(), "v2027.3.1") }) {
		t.Fatalf("no refusal was logged; log %q", b.log())
	}
	return p, b
}

// Criteria 16 and 17: looks that find nothing changed log the refusal once and
// pull no deployer image again; a newly listed version is noticed.
func TestPollSchemaLoopUnchangedThenANewVersion(t *testing.T) {
	t.Parallel()
	p, b := psWaiting(t)
	p.psLooks(t, b, 3)
	if got := psLinesHolding(b.log(), "v2027.3.1"); got != 1 {
		t.Errorf("%d lines name the refused version over three looks; want 1: %q", got, b.log())
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 2 {
		t.Errorf("pulls %v over three looks; want one of each of the two versions", pulls)
	}
	if starts := p.eng.calls("start "); len(starts) != 0 {
		t.Fatalf("started %v; want nothing", starts)
	}

	p.psList("v2027.2.1", "v2027.3.1", "v2027.4.1")
	p.psAwaitDeploy(t, b, "v2027.4.1")
}

// Criteria 15 and 17: a changed running tag is noticed.
func TestPollSchemaLoopNoticesTheRunningTag(t *testing.T) {
	t.Parallel()
	p, b := psWaiting(t)
	p.psRun("run9", "v2027.1.1", 1800)
	p.psAwaitDeploy(t, b, "v2027.2.1")
}

// Criteria 15 and 17: a changed schema record is noticed.
func TestPollSchemaLoopNoticesTheSchemaRecord(t *testing.T) {
	t.Parallel()
	p := psNew(t, "v2027.1.1")
	p.psAdd("v2027.2.1", 2000, 500, "removal")

	// The stand-in's settings are fixed for a running process, so a docker
	// before it on PATH reads the schema record from a file at each call.
	dir := t.TempDir()
	row := filepath.Join(dir, "schema-record")
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path+".new", []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
	}
	write(row, psSchemaRow(5000, 4500, "removal")+"\n", 0o644)
	write(filepath.Join(dir, "docker"), "#!/usr/bin/env bash\n"+
		"DOCKER_SCHEMA_RECORD=$(cat '"+row+"') exec '"+filepath.Join(p.eng.bin, "docker")+"' \"$@\"\n", 0o755)

	b := p.startPoll(t, "ACCEPTS=releases", "POLL_INTERVAL=1", "PATH="+dir+":"+p.eng.bin+":"+os.Getenv("PATH"))
	p.psLooks(t, b, 3)
	if starts := p.eng.calls("start "); len(starts) != 0 {
		t.Fatalf("started %v against a schema that serves neither; log %q", starts, b.log())
	}
	if got := psLinesHolding(b.log(), "v2027.2.1"); got != 1 {
		t.Errorf("%d lines name the refused version over three looks; want 1: %q", got, b.log())
	}
	if pulls := p.eng.calls("pull "); len(pulls) != 1 {
		t.Errorf("pulls %v over three looks; want one", pulls)
	}

	write(row, psSchemaRow(5000, 1000, "removal")+"\n", 0o644)
	p.psAwaitDeploy(t, b, "v2027.2.1")
}
