package deployscripts_test

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// These tests run a whole deploy against the stand-in for
// docker, which records each `exec` into Postgres's container: the deploy's
// report is read from those records.

// psqlCall is one `docker exec` into Postgres's container as the stand-in
// recorded it.
type psqlCall struct {
	others []string          // the arguments that are not variables, after the container's id
	vars   map[string]string // the psql variables given with -v
	stdin  string
	status string // the status text, decoded from standard input
	// statusFault says how standard input fails to give the status text,
	// and is empty when it does.
	statusFault string
}

var psqlVariable = regexp.MustCompile(`^(started_by|exit_code|tag|version|ON_ERROR_STOP)=`)

// statusSet is the start of a report's standard input: the status text in
// base64, on one line, and then the statement.
var statusSet = regexp.MustCompile(`^\\set status_base64 '([A-Za-z0-9+/]*={0,2})'\nINSERT INTO deploy_report `)

// parsePsql reads the arguments the stand-in recorded, one to a line, and the
// status text from standard input.
func parsePsql(args, stdin string) psqlCall {
	call := psqlCall{vars: map[string]string{}, stdin: stdin}
	lines := strings.Split(strings.TrimSuffix(args, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if lines[i] == "-v" && i+1 < len(lines) && psqlVariable.MatchString(lines[i+1]) {
			name, value, _ := strings.Cut(lines[i+1], "=")
			call.vars[name] = value
			i++
			continue
		}
		call.others = append(call.others, lines[i])
	}
	m := statusSet.FindStringSubmatch(stdin)
	if m == nil {
		call.statusFault = fmt.Sprintf("standard input %q does not set status_base64 before the insert", stdin)
		return call
	}
	decoded, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		call.statusFault = fmt.Sprintf("status_base64 %q is not base64: %v", m[1], err)
		return call
	}
	call.status = string(decoded)
	return call
}

// psqlCalls lists the calls made into Postgres's container, in order.
func (e *engine) psqlCalls() []psqlCall {
	var out []psqlCall
	for n := 1; ; n++ {
		dir := filepath.Join(e.state, "psql", strconv.Itoa(n))
		args, err := os.ReadFile(filepath.Join(dir, "args"))
		if err != nil {
			return out
		}
		stdin, err := os.ReadFile(filepath.Join(dir, "stdin"))
		if err != nil {
			e.tb.Fatal(err)
		}
		out = append(out, parsePsql(string(args), string(stdin)))
	}
}

// caddyExecCalls lists the `docker exec` calls that are not into Postgres's
// container: the deploy's own work on Caddy's files, apart from its report.
func (e *engine) caddyExecCalls() []string {
	var out []string
	for _, call := range e.calls("exec ") {
		if !strings.Contains(call, " postgres-container") {
			out = append(out, call)
		}
	}
	return out
}

// reportExecCalls lists the `docker exec` calls that write a report, apart
// from the deploy's read of the schema record.
func (e *engine) reportExecCalls() []string {
	var out []string
	for _, call := range e.calls("exec -i postgres-container") {
		if strings.Contains(call, " -v started_by=") {
			out = append(out, call)
		}
	}
	return out
}

// outcomeLine is the line of a deploy's log that says how it ended.
var outcomeLine = regexp.MustCompile(`(?m)^\d{2}:\d{2}:\d{2} deploy: ((?:succeeded|failed with exit code \d+), .*)$`)

var notStored = regexp.MustCompile(`(?m)^\d{2}:\d{2}:\d{2} deploy: the report of this deploy was not stored: .+$`)

// psqlReference finds what in a statement follows a colon, other than the
// colons of a cast.
var psqlReference = regexp.MustCompile(`(?:^|[^:\w]):([A-Za-z_'"][A-Za-z0-9_']*)`)

var reportVariables = []string{"started_by", "exit_code", "tag", "version"}

// statusNow is what the deployer's status prints for the environment now.
func (st *stage) statusNow(t *testing.T, environment string) string {
	t.Helper()
	res := st.runWith([]string{"REGISTRY_TIMEOUT=3"}, "", "status", environment)
	if res.code != 0 {
		t.Fatalf("status: exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	return strings.TrimRight(res.stdout, "\n")
}

// wantReport checks that exactly one report was written, as the criteria say,
// with the values given, and returns it.
func (st *stage) wantReport(t *testing.T, environment string, want map[string]string) psqlCall {
	t.Helper()
	calls := st.eng.psqlCalls()
	if len(calls) != 1 {
		t.Fatalf("%d calls into Postgres's container; want one", len(calls))
	}
	c := calls[0]
	for name, value := range want {
		if got, ok := c.vars[name]; !ok || got != value {
			t.Errorf("psql variable %s is %q (given: %v); want %q", name, got, ok, value)
		}
	}
	for _, name := range reportVariables {
		if _, ok := c.vars[name]; !ok {
			t.Errorf("psql variable %s is not given with -v", name)
		}
		if !strings.Contains(c.stdin, ":'"+name+"'") {
			t.Errorf("the statement %q does not use :'%s'", c.stdin, name)
		}
	}
	if c.statusFault != "" {
		t.Error(c.statusFault)
	}
	if !strings.Contains(c.stdin, "convert_from(decode(:'status_base64', 'base64'), 'UTF8')") {
		t.Errorf("the statement %q does not decode status_base64", c.stdin)
	}
	for _, m := range psqlReference.FindAllStringSubmatch(c.stdin, -1) {
		if !regexp.MustCompile(`^'(started_by|exit_code|tag|version|status_base64)'$`).MatchString(m[1]) {
			t.Errorf("the statement uses :%s; want only :'name' of the five values", m[1])
		}
	}
	for _, arg := range c.others {
		for _, line := range strings.Split(c.status, "\n") {
			if len(line) > 8 && strings.Contains(arg, line) {
				t.Errorf("the argument %q of psql holds the line %q of status", arg, line)
			}
		}
	}
	for _, value := range []string{c.vars["tag"], c.status} {
		if value != "" && strings.Contains(c.stdin, value) {
			t.Errorf("the statement %q holds the value %q; want values to reach psql as variables only", c.stdin, value)
		}
	}
	if !strings.Contains(strings.ToUpper(c.stdin), "INSERT INTO DEPLOY_REPORT") ||
		!strings.Contains(strings.ToUpper(c.stdin), "ON CONFLICT (ONLY_ROW)") {
		t.Errorf("the statement %q is not an insert into deploy_report that replaces the row on conflict of only_row", c.stdin)
	}
	for flag, value := range map[string]string{"-U": "nommie", "-d": "nommie"} {
		if i := slices.Index(c.others, flag); i < 0 || i+1 >= len(c.others) || c.others[i+1] != value {
			t.Errorf("psql arguments %v; want %s %s", c.others, flag, value)
		}
	}
	if !slices.Contains(c.others, "psql") {
		t.Errorf("arguments %v; want psql", c.others)
	}
	if exec := st.eng.reportExecCalls(); len(exec) != 1 || !strings.HasPrefix(exec[0], "exec -i postgres-container1 psql ") {
		t.Errorf("exec calls into Postgres %v; want one `exec -i postgres-container1 psql ...`", exec)
	}
	label := "label=com.docker.swarm.service.name=nommie-" + environment + "_postgres"
	found := false
	for _, call := range st.eng.calls("ps -q") {
		if strings.Contains(call, label) {
			found = true
		}
	}
	if !found {
		t.Errorf("ps calls %v; want the running containers of nommie-%s_postgres asked for", st.eng.calls("ps -q"), environment)
	}
	return c
}

// wantOutcomeLog checks a deploy's log: one line says how it ended, with
// outcome, and no line of status is in it.
func wantOutcomeLog(t *testing.T, stderr, outcome, status string) {
	t.Helper()
	var lines []string
	for _, m := range outcomeLine.FindAllStringSubmatch(stderr, -1) {
		lines = append(lines, m[1])
	}
	if !slices.Equal(lines, []string{outcome}) {
		t.Errorf("the log's lines of how the deploy ended are %q; want %q alone, in %q", lines, outcome, stderr)
	}
	for _, line := range strings.Split(status, "\n") {
		if line != "" && strings.Contains(stderr, line) {
			t.Errorf("the log holds the line %q of status: %q", line, stderr)
		}
	}
}

func succeeded(by, version string) string {
	return fmt.Sprintf("succeeded, started by %s, tag %s, version %s", by, deployTag, version)
}

func failedWith(code int, by, version string) string {
	return fmt.Sprintf("failed with exit code %d, started by %s, tag %s, version %s", code, by, deployTag, version)
}

// Criteria 1, 2, 3 and 7: a deploy that succeeds writes its report once,
// through psql in the one Postgres container, with the five values, and logs
// how it ended.
func TestDeployWritesItsReportWhenItSucceeds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		extra       []string
		by, version string
	}{
		{"by default", nil, "manual", "none"},
		{"automatic, of a version", []string{"DEPLOY_STARTED_BY=automatic", "DEPLOY_VERSION=v2027.3.1"}, "automatic", "v2027.3.1"},
	}
	for i, c := range cases {
		environment := environments[i%2]
		t.Run(environment+", "+c.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, environment)
			res := st.deployRun(environment, append([]string{"REGISTRY_TIMEOUT=3"}, c.extra...)...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
			}
			got := st.wantReport(t, environment, map[string]string{
				"started_by": c.by, "exit_code": "0", "tag": deployTag, "version": c.version,
			})
			status := st.statusNow(t, environment)
			if got.status != status {
				t.Errorf("status written %q; want what status prints, %q", got.status, status)
			}
			if first, _, _ := strings.Cut(got.status, "\n"); first != "environment: "+environment {
				t.Errorf("the first line of status is %q; want environment: %s", first, environment)
			}
			wantOutcomeLog(t, res.stderr, succeeded(c.by, c.version), status)
			st.wantNoLock(t, environment)
		})
	}
}

// A further INT or TERM while the deploy ends is ignored: the lock is released
// and the report written all the same.
func TestDeployIgnoresASecondSignalWhileItWritesItsReport(t *testing.T) {
	t.Parallel()
	st := deployStage(t, "local")
	st.eng.set("DOCKER_SECRET_LS_BLOCK", "1")
	st.eng.set("REPORT_TIMEOUT", "3")
	cmd := startBlockedDeploy(t, st, "local")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	// The deploy is ending once it asks for status, which looks for the secrets
	// a second time. Blocked there and not at the write, since a deploy that a
	// signal ended at the write would already have sent the report.
	asked := func() bool { return len(st.eng.calls("secret ls")) > 1 }
	for deadline := time.Now().Add(20 * time.Second); !asked() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	// The lock is released before the report, so it is gone now.
	st.wantNoLock(t, "local")
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGINT} {
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
	}
	err := cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 143 {
		t.Errorf("the stopped deploy ended with %v; want exit 143, as the first signal made it", err)
	}
	st.wantNoLock(t, "local")
	st.wantReport(t, "local", map[string]string{"exit_code": "143"})
}

// A deploy that fails after it took the lock writes its own non-zero exit code
// and still exits with it.
func TestDeployWritesItsReportWhenItFails(t *testing.T) {
	t.Parallel()
	const environment = "check"
	st := deployStage(t, environment)
	// The migration fails.
	st.eng.set("DOCKER_FAIL", "stack:deploy")
	res := st.deployRun(environment, "REGISTRY_TIMEOUT=3", "DEPLOY_STARTED_BY=automatic", "DEPLOY_VERSION=v2027.3.1")
	if res.code == 0 {
		t.Fatalf("exit 0; want the deploy to fail, stderr %q", res.stderr)
	}
	st.wantReport(t, environment, map[string]string{
		"started_by": "automatic", "exit_code": strconv.Itoa(res.code), "tag": deployTag, "version": "v2027.3.1",
	})
	wantOutcomeLog(t, res.stderr, failedWith(res.code, "automatic", "v2027.3.1"), st.statusNow(t, environment))
	st.wantNoLock(t, environment)
}

// Criterion 3: a deploy stopped by TERM writes 143, and by INT 130.
func TestDeployWritesItsReportWhenItIsStopped(t *testing.T) {
	t.Parallel()
	for sig, code := range map[syscall.Signal]int{syscall.SIGINT: 130, syscall.SIGTERM: 143} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "local")
			cmd := startBlockedDeploy(t, st, "local")
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != code {
				t.Errorf("the stopped deploy ended with %v; want exit %d", err, code)
			}
			st.wantReport(t, "local", map[string]string{
				"started_by": "manual", "exit_code": strconv.Itoa(code), "tag": deployTag, "version": "none",
			})
			st.wantNoLock(t, "local")
		})
	}
}

// A public environment's stored values are checked after the lock is taken, so a
// deploy refused over them writes a report, with exit code 1.
func TestDeployRefusedOverItsStoredValuesWritesAReport(t *testing.T) {
	t.Parallel()
	st := newStage(t) // nothing is stored
	res := st.runWith([]string{"IMAGE_TAG=" + deployTag, "REGISTRY_TIMEOUT=3"}, "", "deploy", "check")
	if res.code != 1 {
		t.Fatalf("exit %d, stderr %q; want 1", res.code, res.stderr)
	}
	st.wantReport(t, "check", map[string]string{
		"started_by": "manual", "exit_code": "1", "tag": deployTag, "version": "none",
	})
	st.wantNoLock(t, "check")
}

// A report that cannot be written is logged in one line, with the lock released
// and the exit code the deploy would have had anyway.
func TestDeployThatCannotWriteItsReportEndsAsItWouldHave(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, environment string
		extra             []string
		code              int
		outcome           string
	}{
		{
			"docker exec fails and the deploy succeeds", "local",
			[]string{"DOCKER_PSQL_FAIL=refused by the test"}, 0, succeeded("manual", "none"),
		},
		{
			"docker exec runs past REPORT_TIMEOUT and the deploy fails", "check",
			[]string{"DOCKER_ASK_SITE_EXIT=7", "DOCKER_PSQL_BLOCK=1", "REPORT_TIMEOUT=2"}, 1, failedWith(1, "manual", "none"),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, c.environment)
			begin := time.Now()
			res := st.deployRun(c.environment, append([]string{"REGISTRY_TIMEOUT=3"}, c.extra...)...)
			// The fake blocks for 60 seconds: REPORT_TIMEOUT cuts it off.
			if took := time.Since(begin); took > 40*time.Second {
				t.Errorf("the deploy took %v; want the blocked call cut off by REPORT_TIMEOUT", took)
			}
			if res.code != c.code {
				t.Errorf("exit %d, stderr %q; want %d, as when the report is stored", res.code, res.stderr, c.code)
			}
			if n := len(notStored.FindAllString(res.stderr, -1)); n != 1 {
				t.Errorf("stderr %q holds %d lines `the report of this deploy was not stored: ...`; want one", res.stderr, n)
			}
			if got := len(st.eng.psqlCalls()); got != 1 {
				t.Errorf("%d calls into Postgres's container; want one", got)
			}
			wantOutcomeLog(t, res.stderr, c.outcome, st.statusNow(t, c.environment))
			st.wantNoLock(t, c.environment)
		})
	}
}

// Criterion 6: status that runs past REPORT_TIMEOUT does not keep the report
// from being written: its status is whatever status had printed by then.
func TestDeployWritesItsReportWhenStatusRunsPastTheTimeout(t *testing.T) {
	t.Parallel()
	const environment = "check"
	st := deployStage(t, environment)
	begin := time.Now()
	res := st.deployRun(environment, "DOCKER_SECRET_LS_BLOCK=1", "REPORT_TIMEOUT=2", "REGISTRY_TIMEOUT=3")
	// The fake blocks for 60 seconds: the deploy must end by the limit.
	if took := time.Since(begin); took > 30*time.Second {
		t.Errorf("the deploy took %v with REPORT_TIMEOUT=2; want status cut off well before the 60 second block", took)
	}
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	got := st.wantReport(t, environment, map[string]string{
		"started_by": "manual", "exit_code": "0", "tag": deployTag, "version": "none",
	})
	full := st.statusNow(t, environment)
	if !strings.HasPrefix(full, got.status) {
		t.Errorf("status written %q is no beginning of what status prints, %q", got.status, full)
	}
	if len(got.status) >= len(full) {
		t.Errorf("status written %q is all of what status prints; want less, as it was cut off", got.status)
	}
	wantOutcomeLog(t, res.stderr, succeeded("manual", "none"), got.status)
	if lines := statusFaultLines(res.stderr, "did not finish"); len(lines) != 1 {
		t.Errorf("lines saying status did not finish: %q; want one", lines)
	}
	if n := len(notStored.FindAllString(res.stderr, -1)); n != 0 {
		t.Errorf("stderr %q says the report was not stored", res.stderr)
	}
	st.wantNoLock(t, environment)
}

// The log holds no address of SITE_ADMIN_EMAIL or SITE_ALLOWED_EMAILS, stored
// or in effect, masked or not; the stored report holds them whole.
func TestDeployKeepsEmailsOutOfTheLogAndStoresThemWhole(t *testing.T) {
	t.Parallel()
	example := readExample(t)
	cases := []struct {
		name                      string
		adminNow, adminStored     string
		allowedNow, allowedStored string
		addresses                 []string
		wantInStored              []string
	}{
		{
			name:     "an exact email, nothing pending",
			adminNow: "alex.smith@example.com", adminStored: "alex.smith@example.com",
			allowedNow: "alex.smith@example.com,*@corp.example", allowedStored: "alex.smith@example.com,*@corp.example",
			addresses:    []string{"alex.smith@example.com"},
			wantInStored: []string{"SITE_ADMIN_EMAIL: alex.smith@example.com"},
		},
		{
			name:     "a pending change, old -> new",
			adminNow: "pat.jones@example.org", adminStored: "alex.smith@example.com",
			allowedNow: "pat.jones@example.org,keep@example.net", allowedStored: "alex.smith@example.com,*@corp.example,keep@example.net",
			addresses:    []string{"alex.smith@example.com", "pat.jones@example.org", "keep@example.net"},
			wantInStored: []string{"SITE_ADMIN_EMAIL: pat.jones@example.org -> alex.smith@example.com", "*@corp.example"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			st := deployStage(t, "check")
			st.useRealStacks()
			stored := withLine(withLine(example, "SITE_ADMIN_EMAIL", "SITE_ADMIN_EMAIL="+c.adminStored),
				"SITE_ALLOWED_EMAILS", "SITE_ALLOWED_EMAILS="+c.allowedStored)
			st.eng.addConfig(valuesConfig("check"), stored)
			st.eng.setService(backendOf("check"), service{
				Image: publicPrefix + "nommie-backend:oldtag", Labels: []string{"nommie.started-by=automatic"},
				Replicas: 1, Running: 1,
				Env: []string{"ADMIN_EMAIL=" + c.adminNow, "ALLOWED_EMAILS=" + c.allowedNow},
			})
			res := st.deployRun("check", "REGISTRY_TIMEOUT=3")
			got := st.wantReport(t, "check", map[string]string{"tag": deployTag})
			for _, want := range c.wantInStored {
				if !strings.Contains(got.status, want) {
					t.Errorf("the stored status %q does not hold %q", got.status, want)
				}
			}
			for _, address := range append([]string{"***@"}, c.addresses...) {
				if strings.Contains(res.stderr, address) {
					t.Errorf("the log holds %s: %q", address, res.stderr)
				}
			}
			// Nor does a command line hold them, whole or in base64.
			commands := readText(t, st.eng.log)
			encoded := base64.StdEncoding.EncodeToString([]byte(got.status))
			for _, part := range append([]string{encoded[:20]}, c.addresses...) {
				if strings.Contains(commands, part) {
					t.Errorf("a docker command holds %q", part)
				}
			}
			outcome := succeeded("manual", "none")
			if res.code != 0 {
				outcome = failedWith(res.code, "manual", "none")
			}
			wantOutcomeLog(t, res.stderr, outcome, got.status)
		})
	}
}

// statusFaultLines lists the lines of a deploy's log, other than its
// not-stored line, that speak of status and hold the phrase.
func statusFaultLines(log, phrase string) []string {
	var out []string
	for _, line := range strings.Split(log, "\n") {
		if notStored.MatchString(line) {
			continue
		}
		if strings.Contains(line, "status") && strings.Contains(line, phrase) {
			out = append(out, line)
		}
	}
	return out
}

// Criterion 8a: status gives the registry REGISTRY_TIMEOUT seconds and past
// that prints `highest: unknown` and every other line as it would otherwise.
func TestStatusGivesTheRegistryItsTimeout(t *testing.T) {
	t.Parallel()
	p := newStatusStage(t)
	var asked atomic.Int32
	done := make(chan struct{})
	srv := serveHandler(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		select {
		case <-r.Context().Done():
		case <-done:
		}
	}))
	t.Cleanup(func() { close(done) })
	p.write("deploy/registry", hostOf(srv)+"/owner\n", 0o644)
	begin := time.Now()
	res := p.runWith([]string{"REGISTRY_TIMEOUT=1"}, "", "status", plEnv)
	// curl's own limit in list-tags is 30 seconds: the answer must come
	// from REGISTRY_TIMEOUT.
	if took := time.Since(begin); took > 10*time.Second {
		t.Errorf("status took %v with REGISTRY_TIMEOUT=1; want it to give up at once", took)
	}
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	want := baseWant(p)
	want.highest = "unknown"
	if res.stdout != want.String() {
		t.Errorf("stdout\n%s\nwant\n%s", res.stdout, want)
	}
	if asked.Load() == 0 {
		t.Error("the registry was never asked")
	}
}
