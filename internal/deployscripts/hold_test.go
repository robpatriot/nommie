package deployscripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// What follows a hold: status, resume and the admin page's columns.

// Criterion 19.
func TestNeedsStatusSaysWhyItIsHeld(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		labels []string
		held   string
	}{
		"the poller's hold": {[]string{"nommie.started-by=manual", needsHeldLabel + "=" + needsHeldFor}, "yes, " + needsHeldFor},
		"a person's":        {[]string{"nommie.started-by=manual"}, "yes"},
		"not held":          {[]string{"nommie.started-by=automatic"}, "no"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newStatusStage(t)
			p.labelledBackend(c.labels...)
			want := baseWant(p)
			want.held, want.backends = c.held, "1"
			res := p.status()
			if res.code != 0 || res.stdout != want.String() {
				t.Errorf("exit %d, stdout\n%s\nwant\n%s", res.code, res.stdout, want)
			}
			if strings.Contains(res.stdout+res.stderr, "resume") {
				t.Errorf("status gives a command: stdout %q, stderr %q", res.stdout, res.stderr)
			}
		})
	}
}

var (
	needsSetClause = regexp.MustCompile(`(?is)^\s*UPDATE\s+deploy_report\s+SET\s+(.*?)(\s+WHERE\s.*?)?(\s+RETURNING\s.*?)?;?\s*$`)
	needsAssigned  = regexp.MustCompile(`(?:^|,)\s*([a-z_]+)\s*=`)
)

// wantHoldWrite checks that a statement updates deploy_report's three columns
// and no other, and returns what it gives them.
func wantHoldWrite(t *testing.T, call psqlCall) string {
	t.Helper()
	m := needsSetClause.FindStringSubmatch(call.stdin)
	if m == nil {
		t.Fatalf("statement %q; want an update of deploy_report", call.stdin)
	}
	var columns []string
	for _, a := range needsAssigned.FindAllStringSubmatch(m[1], -1) {
		columns = append(columns, a[1])
	}
	slices.Sort(columns)
	if !slices.Equal(columns, []string{"held_at", "held_reason", "held_version"}) {
		t.Errorf("statement %q sets %v; want held_at, held_version and held_reason alone", call.stdin, columns)
	}
	return m[1]
}

// given are the values of the -v arguments of a psql call, by name.
func given(call psqlCall) map[string]string {
	out := map[string]string{}
	for i := 0; i+1 < len(call.others); i++ {
		if call.others[i] == "-v" {
			name, value, _ := strings.Cut(call.others[i+1], "=")
			out[name] = value
		}
	}
	return out
}

// Criterion 21: what a hold writes.
func TestNeedsHoldWritesTheThreeColumns(t *testing.T) {
	t.Parallel()
	p := needsPoll(t, "3")
	res := p.look("releases")
	calls := p.eng.psqlCalls()
	if res.code != 0 || len(calls) != 1 {
		t.Fatalf("exit %d, %d psql calls, stderr %q; want 0 and one", res.code, len(calls), res.stderr)
	}
	set := wantHoldWrite(t, calls[0])
	if regexp.MustCompile(`(?i)=\s*NULL`).MatchString(set) {
		t.Errorf("statement %q sets a column to null", calls[0].stdin)
	}
	vars := given(calls[0])
	if vars["held_version"] != "v2027.3.1" || vars["held_reason"] != needsReason {
		t.Errorf("psql variables %v; want the version alone and the reason %q", vars, needsReason)
	}
	if strings.Contains(calls[0].stdin, "v2027.3.1") || strings.Contains(calls[0].stdin, needsOut[0]) {
		t.Errorf("statement %q holds the values; want them as variables", calls[0].stdin)
	}
}

// heldStage is a poll stage that the poller held for what v2027.3.1 lacks.
func heldStage(t *testing.T, exits string) *pollStage {
	t.Helper()
	p := needsPoll(t, exits)
	res := p.look("releases")
	p.wantHeldFor(t, needsHeldFor)
	if t.Failed() {
		t.Fatalf("not held; log %q", res.stderr)
	}
	return p
}

// Criteria 20 and 21: resume, and the look after it.
func TestNeedsResumeLiftsTheHold(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		exits   string
		deploys bool
	}{
		"nothing is missing": {"3 3 0", true},
		"still missing":      {"3", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := heldStage(t, c.exits)
			updates := len(p.eng.calls("service update"))

			res := p.run("", "resume", plEnv)
			if res.code != 0 {
				t.Fatalf("resume: exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got := p.eng.labels(plBackend); slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, needsHeldLabel) }) {
				t.Errorf("labels %v; want %s removed", got, needsHeldLabel)
			}
			if got, _ := p.eng.label(plBackend, "nommie.started-by"); got != "automatic" {
				t.Errorf("nommie.started-by is %q; want automatic", got)
			}
			if got := p.eng.calls("service update")[updates:]; len(got) != 1 {
				t.Errorf("resume ran the updates %v; want one", got)
			}
			p.wantLockGone(t)
			calls := p.eng.psqlCalls()
			if len(calls) != 2 {
				t.Fatalf("%d psql calls; want the hold's and the resume's", len(calls))
			}
			set := wantHoldWrite(t, calls[1])
			if n := len(regexp.MustCompile(`(?i)=\s*NULL`).FindAllString(set, -1)); n != 3 {
				t.Errorf("statement %q sets %d columns to null; want three", calls[1].stdin, n)
			}

			next := p.look("releases")
			if c.deploys {
				p.wantStarted0(t, next)
				return
			}
			p.wantHeldFor(t, needsHeldFor)
			p.wantNothingDeployed(t, "")
		})
	}
}

// Criterion 21: a deploy's report leaves the three null.
func TestNeedsDeployReportClearsTheHold(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	res := st.deployRun("local", "REGISTRY_TIMEOUT=3")
	calls := st.eng.psqlCalls()
	if res.code != 0 || len(calls) != 1 {
		t.Fatalf("exit %d, %d psql calls, stderr %q; want 0 and one report", res.code, len(calls), res.stderr)
	}
	insert, onConflict, found := strings.Cut(calls[0].stdin, "ON CONFLICT")
	if !found {
		t.Fatalf("statement %q has no ON CONFLICT", calls[0].stdin)
	}
	if strings.Contains(insert, "held_") {
		t.Errorf("statement %q inserts a hold", calls[0].stdin)
	}
	for _, column := range []string{"held_at", "held_version", "held_reason"} {
		if !regexp.MustCompile(`(?i)\b` + column + `\s*=\s*NULL\b`).MatchString(onConflict) {
			t.Errorf("statement %q does not set %s to null on the row it replaces", calls[0].stdin, column)
		}
	}
}

type needsWriteFault struct {
	name, key, value string
	logged           string // what the log must hold, when the fault has a text
}

var needsWriteFaults = []needsWriteFault{
	{"psql fails", "DOCKER_PSQL_FAIL", "refused-by-the-test", "refused-by-the-test"},
	{"no row", "DOCKER_NO_REPORT", "1", ""},
	{"no Postgres container", "DOCKER_POSTGRES_CONTAINERS", "0", ""},
	{"psql does not answer", "DOCKER_PSQL_BLOCK", "1", ""},
}

func needsLines(log string) int { return strings.Count(log, "\n") }

// wantGivenUp checks that a blocked write was given up after some 10 seconds.
func wantGivenUp(t *testing.T, f needsWriteFault, took time.Duration) {
	t.Helper()
	if f.key == "DOCKER_PSQL_BLOCK" && (took < 7*time.Second || took > 30*time.Second) {
		t.Errorf("took %v; want the write given up after 10 seconds", took)
	}
}

// Criterion 22: a hold whose write fails stands, and the failure is logged.
func TestNeedsHoldStandsWhenTheWriteFails(t *testing.T) {
	t.Parallel()
	clean := needsPoll(t, "3").look("releases")
	for _, f := range needsWriteFaults {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			p := needsPoll(t, "3")
			p.eng.set(f.key, f.value)
			// The look reads the schema record from Postgres first.
			p.eng.set("DOCKER_POSTGRES_PS_LATE", "1")
			begin := time.Now()
			res := p.look("releases")
			wantGivenUp(t, f, time.Since(begin))
			if res.code != 0 {
				t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			p.wantHeldFor(t, needsHeldFor)
			p.wantNothingDeployed(t, "")
			p.wantLockGone(t)
			if needsLines(res.stderr) <= needsLines(clean.stderr) || !strings.Contains(res.stderr, f.logged) {
				t.Errorf("log %q does not say that the write failed (%q)", res.stderr, f.logged)
			}
		})
	}
}

// Criterion 22: a resume whose write fails resumes all the same.
func TestNeedsResumeStandsWhenTheWriteFails(t *testing.T) {
	t.Parallel()
	labels := []string{"nommie.started-by=manual", needsHeldLabel + "=" + needsHeldFor}
	ok := newPollStage(t)
	ok.labelledBackend(labels...)
	clean := ok.run("", "resume", plEnv)
	for _, f := range needsWriteFaults {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			p := newPollStage(t)
			p.labelledBackend(labels...)
			p.eng.set(f.key, f.value)
			begin := time.Now()
			res := p.run("", "resume", plEnv)
			wantGivenUp(t, f, time.Since(begin))
			if res.code != 0 {
				t.Errorf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			if got, _ := p.eng.label(plBackend, "nommie.started-by"); got != "automatic" {
				t.Errorf("nommie.started-by is %q; want automatic", got)
			}
			if got, there := p.eng.label(plBackend, needsHeldLabel); there {
				t.Errorf("%s is %q; want it removed", needsHeldLabel, got)
			}
			p.wantLockGone(t)
			if needsLines(res.stderr) <= needsLines(clean.stderr) || !strings.Contains(res.stderr, f.logged) {
				t.Errorf("log %q does not say that the write failed (%q)", res.stderr, f.logged)
			}
		})
	}
}
