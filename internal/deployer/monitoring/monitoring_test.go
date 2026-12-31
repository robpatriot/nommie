package monitoring_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/monitoring"
)

// fake stands for Docker: it records what it is asked and answers as set.
type fake struct {
	asked []string

	upErr   error
	vars    []string
	project string
	file    string
	limit   time.Duration

	downProject string

	ids        []string
	listErr    error
	containers map[string]docker.ServiceContainer
	logged     map[string]int // the lines asked of each container's log

	loki []string // the running containers of the service loki
	run  []string
}

func (f *fake) ComposeUp(_ context.Context, vars []string, project, file string, limit time.Duration, _, _ io.Writer) error {
	f.asked = append(f.asked, "up")
	f.vars, f.project, f.file, f.limit = vars, project, file, limit
	return f.upErr
}

func (f *fake) ComposeDown(_ context.Context, project string, _, _ io.Writer) error {
	f.asked = append(f.asked, "down")
	f.downProject = project
	return nil
}

func (f *fake) ProjectContainers(_ context.Context, project string) ([]string, error) {
	f.asked = append(f.asked, "list "+project)
	return f.ids, f.listErr
}

func (f *fake) RunningServiceContainers(_ context.Context, project, service string) ([]string, error) {
	f.asked = append(f.asked, "running "+project+" "+service)
	return f.loki, nil
}

func (f *fake) ServiceContainer(_ context.Context, id string) (docker.ServiceContainer, error) {
	return f.containers[id], nil
}

func (f *fake) LogEnd(_ context.Context, container string, count int, to io.Writer) error {
	if f.logged == nil {
		f.logged = map[string]int{}
	}
	f.logged[container] = count
	_, err := io.WriteString(to, "log of "+container+"\n")
	return err
}

func (f *fake) RunAttached(_ context.Context, stdout, _ io.Writer, args ...string) error {
	f.asked = append(f.asked, "run")
	f.run = args
	_, err := io.WriteString(stdout, "a line\n")
	return err
}

const upstreamList = `FROM example/loki:1@sha256:aa AS loki
FROM example/logcli:1@sha256:bb AS logcli
FROM example/alloy:1@sha256:cc AS alloy
FROM example/grafana:1@sha256:dd AS grafana
FROM example/prometheus:1@sha256:ee AS prometheus
`

// configs are the configuration files, with the variable that carries each and
// the service that reads it.
var configs = []struct{ file, variable, service string }{
	{"loki-config.yaml", "LOKI_CONFIG", "LOKI"},
	{"alloy-config.alloy", "ALLOY_CONFIG", "ALLOY"},
	{"prometheus.yaml", "PROMETHEUS_CONFIG", "PROMETHEUS"},
	{"grafana.ini", "GRAFANA_CONFIG", "GRAFANA"},
	{"grafana-datasources.yaml", "GRAFANA_DATASOURCES", "GRAFANA"},
	{"grafana-dashboards.yaml", "GRAFANA_DASHBOARDS", "GRAFANA"},
	{"grafana-dashboard-monitoring.json", "GRAFANA_DASHBOARD_MONITORING", "GRAFANA"},
}

var serviceNames = []string{"LOKI", "ALLOY", "PROMETHEUS", "GRAFANA"}

func deployFiles() fstest.MapFS {
	files := fstest.MapFS{"Dockerfile.upstream": {Data: []byte(upstreamList)}}
	for _, c := range configs {
		files[c.file] = &fstest.MapFile{Data: []byte("# " + c.file + "\n")}
	}
	return files
}

type run struct {
	d              *fake
	m              *monitoring.Monitoring
	stdout, stderr bytes.Buffer
}

func newRun(d *fake, environment string, files fstest.MapFS) *run {
	r := &run{d: d}
	r.m = monitoring.New(d, environment, "nommie-"+environment, files, &r.stdout, &r.stderr)
	return r
}

// upVars runs up and returns the variables Compose was given, by name.
func upVars(t *testing.T, environment string, files fstest.MapFS) map[string]string {
	t.Helper()
	r := newRun(&fake{}, environment, files)
	if err := r.m.Up(t.Context()); err != nil {
		t.Fatalf("up: %v", err)
	}
	vars := map[string]string{}
	for _, v := range r.d.vars {
		name, value, _ := strings.Cut(v, "=")
		vars[name] = value
	}
	return vars
}

func TestUp(t *testing.T) {
	t.Parallel()
	d := &fake{}
	if err := newRun(d, "staging", deployFiles()).m.Up(t.Context()); err != nil {
		t.Fatalf("up: %v", err)
	}
	if !slices.Equal(d.asked, []string{"up"}) {
		t.Errorf("Docker was asked %q; want up alone", d.asked)
	}
	if d.project != "nommie-staging-monitoring" || d.file != "monitoring.yaml" || d.limit != 180*time.Second {
		t.Errorf("project %q, file %q, limit %v; want nommie-staging-monitoring, monitoring.yaml, 3m0s",
			d.project, d.file, d.limit)
	}

	vars := upVars(t, "staging", deployFiles())
	want := map[string]string{
		"STACK":            "nommie-staging",
		"LOKI_IMAGE":       "example/loki:1@sha256:aa",
		"ALLOY_IMAGE":      "example/alloy:1@sha256:cc",
		"PROMETHEUS_IMAGE": "example/prometheus:1@sha256:ee",
		"GRAFANA_IMAGE":    "example/grafana:1@sha256:dd",
	}
	for _, c := range configs {
		want[c.variable] = "# " + c.file + "\n"
	}
	for name, value := range want {
		if vars[name] != value {
			t.Errorf("%s is %q; want %q", name, vars[name], value)
		}
	}
	for _, service := range serviceNames {
		if vars[service+"_CONFIG_HASH"] == "" {
			t.Errorf("no %s_CONFIG_HASH", service)
		}
	}
}

func TestUpGrafanaPort(t *testing.T) {
	t.Parallel()
	for environment, port := range map[string]string{
		"local": "3000", "staging": "3001", "production": "3002", "check": "3003", "staging2": "3003",
	} {
		if got := upVars(t, environment, deployFiles())["GRAFANA_PORT"]; got != port {
			t.Errorf("%s: GRAFANA_PORT %q; want %s", environment, got, port)
		}
	}
}

// The hash is what has Compose replace a service.
func TestUpHashesFollowTheFiles(t *testing.T) {
	t.Parallel()
	hashes := func(files fstest.MapFS) map[string]string {
		vars, out := upVars(t, "local", files), map[string]string{}
		for _, service := range serviceNames {
			out[service] = vars[service+"_CONFIG_HASH"]
		}
		return out
	}
	before := hashes(deployFiles())
	if again := hashes(deployFiles()); !maps.Equal(before, again) {
		t.Errorf("with nothing changed the hashes went from %v to %v", before, again)
	}
	for _, c := range configs {
		files := deployFiles()
		files[c.file] = &fstest.MapFile{Data: []byte("# " + c.file + " changed\n")}
		for service, hash := range hashes(files) {
			if changed := hash != before[service]; changed != (service == c.service) {
				t.Errorf("after a change to %s, the hash of %s changed: %v", c.file, service, changed)
			}
		}
	}
}

func unreadyFake() *fake {
	return &fake{
		upErr: errors.New("compose failed"),
		ids:   []string{"id-loki", "id-grafana", "id-alloy", "id-prometheus"},
		containers: map[string]docker.ServiceContainer{
			"id-loki":       {Service: "loki", Status: "running", Health: "healthy"},
			"id-grafana":    {Service: "grafana", Status: "running", Health: "unhealthy"},
			"id-alloy":      {Service: "alloy", Status: "exited"},
			"id-prometheus": {Service: "prometheus", Status: "running", Health: "starting"},
		},
	}
}

func TestUpThatFailsPrintsTheUnreadyLogs(t *testing.T) {
	t.Parallel()
	r := newRun(unreadyFake(), "staging", deployFiles())
	if err := r.m.Up(t.Context()); err == nil {
		t.Fatal("up: no error")
	}
	if want := map[string]int{"id-grafana": 30, "id-alloy": 30, "id-prometheus": 30}; !maps.Equal(r.d.logged, want) {
		t.Errorf("logs read %v; want %v", r.d.logged, want)
	}
	for _, want := range []string{
		"grafana", "unhealthy", "log of id-grafana", "alloy", "exited", "log of id-alloy",
		"prometheus", "starting", "log of id-prometheus",
	} {
		if !strings.Contains(r.stderr.String(), want) {
			t.Errorf("standard error lacks %q:\n%s", want, r.stderr.String())
		}
	}
	if r.stdout.Len() != 0 {
		t.Errorf("standard output %q; want nothing", r.stdout.String())
	}
	if want := []string{"up", "list nommie-staging-monitoring"}; !slices.Equal(r.d.asked, want) {
		t.Errorf("Docker was asked %q; want %q, the containers being left", r.d.asked, want)
	}

	unlisted := unreadyFake()
	unlisted.listErr = errors.New("no list")
	r = newRun(unlisted, "staging", deployFiles())
	if err := r.m.Up(t.Context()); err == nil || r.stderr.Len() == 0 {
		t.Errorf("containers not listed: error %v, standard error %q; want both", err, r.stderr.String())
	}
}

// The folder holds no file: down needs none.
func TestDown(t *testing.T) {
	t.Parallel()
	d := &fake{}
	if err := newRun(d, "staging", fstest.MapFS{}).m.Down(t.Context()); err != nil {
		t.Fatalf("down: %v", err)
	}
	if !slices.Equal(d.asked, []string{"down"}) || d.downProject != "nommie-staging-monitoring" {
		t.Errorf("asked %q of project %q; want down of nommie-staging-monitoring", d.asked, d.downProject)
	}
}

func TestLogs(t *testing.T) {
	t.Parallel()
	for query, want := range map[string]string{
		"backend":                      `{service="backend"}`,
		`{service="caddy"} |= "error"`: `{service="caddy"} |= "error"`,
	} {
		r := newRun(&fake{loki: []string{"id-loki"}}, "staging", deployFiles())
		if err := r.m.Logs(t.Context(), query, []string{"--since", "1h"}); err != nil {
			t.Fatalf("logs %s: %v", query, err)
		}
		if asked := []string{"running nommie-staging-monitoring loki", "run"}; !slices.Equal(r.d.asked, asked) {
			t.Errorf("Docker was asked %q; want %q", r.d.asked, asked)
		}
		args := strings.Join(r.d.run, "\x00")
		for _, part := range [][]string{
			{"--network", "container:id-loki"},
			{"example/logcli:1@sha256:bb"},
			{"query", want, "--since", "1h"},
		} {
			if !strings.Contains(args, strings.Join(part, "\x00")) {
				t.Errorf("logs %s: docker run %q lacks %q", query, r.d.run, part)
			}
		}
		if r.stdout.String() != "a line\n" {
			t.Errorf("logs %s: standard output %q; want the lines alone", query, r.stdout.String())
		}
	}
}

func TestLogsWithMonitoringNotRunning(t *testing.T) {
	t.Parallel()
	r := newRun(&fake{}, "staging", deployFiles())
	if err := r.m.Logs(t.Context(), "backend", nil); err == nil {
		t.Error("logs: no error")
	}
	if r.stdout.Len() != 0 || slices.Contains(r.d.asked, "run") {
		t.Errorf("standard output %q, asked %q; want nothing printed or run", r.stdout.String(), r.d.asked)
	}
}
