package deploy_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/deploy"
	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/images"
	"github.com/robpatriot/nommie/internal/deployer/schema"
)

const (
	tag      = "1111111111111111111111111111111111111111"
	oldTag   = "0000000000000000000000000000000000000000"
	caddyTag = "cccccccccccc"
	prefix   = "reg.example/o/"
	jobRun   = 3
	// skew is how far the daemon's clock is from the deploy's.
	skew = -time.Hour
)

var errDaemon = errors.New("cannot reach the daemon")

// change is the update state of a service from a time after its deploy.
type change struct {
	from  time.Duration
	state string
}

// task is a task of a service's current definition, there from a time after the
// deploy and in its state since then.
type task struct {
	from  time.Duration
	state string
}

// service is how a service of the main stack behaves. Unset, it has as many
// running tasks as it wants from its deploy on, and its update completed.
type service struct {
	wanted int
	states []change
	// tasks are the current ones, when not nil.
	tasks []task
	// old are running tasks of a definition before.
	old int
}

type world struct {
	environment string
	// backends is the caller's number, and startedBy who deploys.
	backends, startedBy string

	stacks   []string
	networks map[string]bool
	ranges   func(since time.Duration) []string
	images   map[string]map[string]string
	running  *docker.Service
	values   map[string]string
	missing  []string
	record   *schema.Record
	services map[string]*service
	// jobs are the states that the tasks of a job's latest run end in, and
	// older those of the run before.
	jobs, older map[string]string
	// current is the set of files that Caddy's volume names.
	current    string
	containers []string
	// jobContainer is the container of a job's task, if any.
	jobContainer string
	siteAddress  string

	// fail gives the error of an operation, by its name.
	fail map[string]error
	// label is who the backend's label says started its deploy.
	label string
	// siteHangs has the question of the site answer only once ctx has ended.
	siteHangs bool
	// servicesDown is for how long from the first question the services cannot
	// be listed.
	servicesDown time.Duration
	// lingers is for how long after it is asked for a network is still there,
	// once its stack is removed; edgeHeld is for how long the edge network
	// cannot be removed by itself.
	lingers  map[string]time.Duration
	edgeHeld time.Duration

	// did are the changes made and the steps looked at, in order, and at
	// when each was first done.
	did        []string
	at         map[string]time.Time
	deployedAt time.Time
	removedAt  map[string]time.Time
	born       time.Time

	// What was asked, for the tests to look at.
	vars      map[string]map[string]string
	files     map[string][]string
	lookedFor []string
	set       map[string]string
	setName   string
	tagged    [2]string
	recorded  string
	siteArgs  []string
	removed   []string
	logsOf    []string

	log bytes.Buffer
}

// newWorld is a public environment "staging", deployed by a person, that runs
// an older commit, with everything in order. It is made inside a synctest
// bubble.
func newWorld() *world {
	w := &world{
		environment: "staging",
		startedBy:   environment.Manual,
		stacks:      []string{"nommie-staging"},
		networks:    map[string]bool{"nommie-staging_default": true, "nommie-staging_edge": true},
		ranges:      func(time.Duration) []string { return []string{"10.0.7.0/24"} },
		images:      map[string]map[string]string{},
		values: map[string]string{
			"SITE_HOST": "nommie.example.com", "SITE_DNS_RECORD": "manual", "SITE_DNS_ZONE": "example.com",
			"SITE_CLIENT_ID": "id.apps.googleusercontent.com", "SITE_ADMIN_EMAIL": "admin@example.com",
			"SITE_ALLOWED_EMAILS": "admin@example.com", "SITE_BACKENDS": "2", "SITE_DEPLOYS": "manual",
			"SITE_ACCEPTS": "releases", "SITE_POLL_INTERVAL": "3600",
		},
		services: map[string]*service{
			"postgres": {wanted: 1}, "backend": {wanted: 2}, "caddy": {wanted: 1},
			"frontend": {wanted: 1}, "poller": {wanted: 0},
		},
		jobs:        map[string]string{},
		older:       map[string]string{},
		containers:  []string{"caddy1"},
		siteAddress: "https://nommie.example.com",
		fail:        map[string]error{},
		lingers:     map[string]time.Duration{},
		at:          map[string]time.Time{},
		removedAt:   map[string]time.Time{},
		born:        time.Now(),
		vars:        map[string]map[string]string{},
		files:       map[string][]string{},
	}
	for _, image := range []string{
		"nommie-caddy:" + caddyTag, "nommie-frontend:" + tag, "nommie-deployer:" + tag, "nommie-backend:" + tag,
	} {
		w.images[prefix+image] = map[string]string{}
	}
	w.target(2000)
	w.runs(1000)
	return w
}

// local turns the world into local staging.
func (w *world) local() *world {
	w.environment = environment.Local
	w.stacks = []string{"nommie-local"}
	w.networks = map[string]bool{"nommie-local_default": true, "nommie-local_edge": true}
	images := map[string]map[string]string{}
	for name, labels := range w.images {
		images[strings.TrimPrefix(name, prefix)] = labels
	}
	images["nommie-fakeidp:"+tag] = map[string]string{}
	w.images = images
	w.running.Image = strings.TrimPrefix(w.running.Image, prefix)
	w.siteAddress = "https://localhost:8443"
	return w
}

// first turns the world into one with no stack and no network.
func (w *world) first() *world {
	w.stacks, w.running = nil, nil
	w.networks = map[string]bool{}
	return w
}

func (w *world) stack() string { return "nommie-" + w.environment }

func (w *world) image(name string) string {
	if w.environment == environment.Local {
		return name
	}
	return prefix + name
}

// target gives the image of the commit to deploy its commit time and record.
func (w *world) target(commitTime int) {
	w.images[w.image("nommie-backend:"+tag)] = map[string]string{
		environment.CommitTime: fmt.Sprint(commitTime),
		"nommie.serves-from":   "500 v2027.1.1 removal",
		"nommie.tags-as-held":  "no",
	}
}

// runs makes the backend run an older commit of this commit time.
func (w *world) runs(commitTime int) {
	replicas := 2
	w.running = &docker.Service{Image: w.image("nommie-backend:"+oldTag) + "@sha256:0123", Replicas: &replicas}
	w.images[w.image("nommie-backend:"+oldTag)] = map[string]string{environment.CommitTime: fmt.Sprint(commitTime)}
}

func deployFiles() fstest.MapFS {
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	return fstest.MapFS{
		"Dockerfile.upstream": file("FROM postgres:18@sha256:abc AS postgres\n"),
		"Caddyfile":           file("import dynamic-dns\nimport hsts\n"),
		"dynamic-dns.manual":  file("# by hand\n"),
		"dynamic-dns.dynamic": file("dynamic_dns {\n\tdomains {\n\t\tZONE LABEL\n\t}\n}\n"),
		"hsts.local":          file("# no hsts\n"),
		"hsts.public":         file("header Strict-Transport-Security max-age=1\n"),
		"migrate.yaml":        file(""),
		"migrate.local.yaml":  file(""),
		"publish.yaml":        file(""),
	}
}

func (w *world) deploy() *deploy.Deploy {
	var names []string
	for name := range w.values {
		names = append(names, name)
	}
	slices.Sort(names)
	set := images.Set{Prefix: prefix, Tag: tag, CaddyTag: caddyTag}
	if w.environment == environment.Local {
		set.Prefix = ""
	}
	return deploy.New(w, w, deploy.Settings{
		Name: w.environment, Images: set, Version: "v2027.2.1", StartedBy: w.startedBy, Backends: w.backends,
		Secrets: []string{"db_password", "google_client_secret"}, Names: names,
		RollbackLimit: 120 * time.Second, PollerLimit: 60 * time.Second, RecordLimit: 10 * time.Second,
		DownLimit: 60 * time.Second, Files: deployFiles(), Log: &w.log, Command: "deploy",
	})
}

// run runs the deploy of a world in a bubble, where time passes at once.
func run(t *testing.T, name string, prepare func(w *world), check func(t *testing.T, w *world, err error)) {
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld()
			if prepare != nil {
				prepare(w)
			}
			err := w.deploy().Run(t.Context())
			check(t, w, err)
			if t.Failed() {
				t.Logf("done: %q\nerror: %v\nlog:\n%s", w.did, err, w.log.String())
			}
		})
	})
}

func (w *world) event(name string) {
	if _, ok := w.at[name]; !ok {
		w.at[name] = time.Now()
	}
	w.did = append(w.did, name)
}

// once records a step that is looked at again and again, the first time only.
func (w *world) once(name string) {
	if !slices.Contains(w.did, name) {
		w.event(name)
	}
}

// between is the time from the first of one event to the first of another, or
// to now when the other is empty.
func (w *world) between(from, to string) time.Duration {
	start, ok := w.at[from]
	if !ok {
		return -1
	}
	if to == "" {
		return time.Since(start)
	}
	end, ok := w.at[to]
	if !ok {
		return -1
	}
	return end.Sub(start)
}

// Docker.

func (w *world) RenderStack(_ context.Context, _ []string, files ...string) error {
	name := strings.TrimSuffix(files[0], ".yaml")
	if name == "postgres" {
		name = "main"
	}
	w.files["render "+name] = files
	return w.fail["render "+name]
}

func (w *world) DeployStack(ctx context.Context, vars []string, stack string, prune bool, files ...string) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	set := map[string]string{}
	for _, entry := range vars {
		name, value, _ := strings.Cut(entry, "=")
		set[name] = value
	}
	var name string
	switch {
	case stack == w.stack()+"-migrate":
		name = "migrate"
	case stack == w.stack()+"-publish":
		name = "publish"
	case stack != w.stack():
		name = stack
	case !prune:
		name = "postgres"
	case set["BACKEND_REPLICAS"] == "0":
		name = "first"
	default:
		name = "main"
	}
	w.event("deploy " + name)
	w.vars[name], w.files[name] = set, files
	if err := w.fail["deploy "+name]; err != nil {
		return err
	}
	if stack == w.stack() {
		w.deployedAt = time.Now()
		w.networks[w.stack()+"_default"] = true
	}
	if !slices.Contains(w.stacks, stack) {
		w.stacks = append(w.stacks, stack)
	}
	return nil
}

func (w *world) Stacks(context.Context) ([]string, error) {
	return slices.Clone(w.stacks), w.fail["stack ls"]
}

func (w *world) RemoveStack(ctx context.Context, name string) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	w.event("remove stack " + name)
	if err := w.fail["remove stack "+name]; err != nil {
		return err
	}
	w.stacks = slices.DeleteFunc(w.stacks, func(s string) bool { return s == name })
	own := map[string][]string{
		w.stack():              {w.stack() + "_default", w.stack() + "_edge", w.stack() + "_poller"},
		w.stack() + "-publish": {w.stack() + "-publish_default"},
	}
	for _, network := range own[name] {
		w.removedAt[network] = time.Now()
	}
	return nil
}

func (w *world) has(name string) bool {
	if at, removed := w.removedAt[name]; removed && time.Since(at) >= w.lingers[name] {
		delete(w.networks, name)
		delete(w.removedAt, name)
	}
	return w.networks[name]
}

func (w *world) HasNetwork(ctx context.Context, name string) (bool, error) {
	if ctx.Err() != nil {
		return false, context.Cause(ctx)
	}
	if err := w.fail["network ls "+name]; err != nil {
		return false, err
	}
	return w.has(name), nil
}

func (w *world) NetworkRanges(context.Context, string) ([]string, error) {
	w.once("read range")
	return w.ranges(w.between("read range", "")), w.fail["network inspect"]
}

func (w *world) CreateNetwork(_ context.Context, name, stack string) error {
	w.event("create network " + name + " of " + stack)
	if err := w.fail["create network"]; err != nil {
		return err
	}
	w.networks[name] = true
	return nil
}

func (w *world) RemoveNetwork(_ context.Context, name string) error {
	// One whose stack is still being removed is in use.
	_, going := w.removedAt[name]
	if going && w.has(name) || time.Since(w.born) < w.edgeHeld {
		return &docker.Error{Command: "docker network rm", Code: 1, Message: "in use"}
	}
	w.event("remove network " + name)
	delete(w.networks, name)
	return nil
}

func (w *world) short(name string) (string, *service) {
	short := strings.TrimPrefix(name, w.stack()+"_")
	return short, w.services[short]
}

func (w *world) state(s *service) string {
	state := "completed"
	for _, c := range s.states {
		if time.Since(w.deployedAt) >= c.from {
			state = c.state
		}
	}
	return state
}

func (w *world) currentOf(name string, s *service) []docker.Task {
	at := func(from time.Duration) time.Time { return w.deployedAt.Add(from + skew) }
	var tasks []docker.Task
	if s.tasks == nil {
		for i := range s.wanted {
			tasks = append(tasks, docker.Task{ID: fmt.Sprint(name, i), State: "running", Since: at(0)})
		}
		return tasks
	}
	for i, t := range s.tasks {
		if time.Since(w.deployedAt) >= t.from {
			tasks = append(tasks, docker.Task{ID: fmt.Sprint(name, i), State: t.state, Since: at(t.from)})
		}
	}
	return tasks
}

func (w *world) Service(ctx context.Context, name string) (docker.Service, error) {
	if ctx.Err() != nil {
		return docker.Service{}, context.Cause(ctx)
	}
	for _, job := range []string{"migrate", "publish"} {
		if name == w.stack()+"-"+job+"_"+job {
			return docker.Service{JobRun: jobRun}, w.fail["inspect "+job]
		}
	}
	short, s := w.short(name)
	if s == nil {
		return docker.Service{}, fmt.Errorf("no service %s", name)
	}
	if short == "poller" {
		w.once("look at the poller")
	}
	wanted := s.wanted
	out := docker.Service{Replicas: &wanted, UpdateState: w.state(s)}
	if short == "backend" {
		out.Labels = map[string]string{environment.StartedBy: w.label}
	}
	if short == "caddy" && w.siteAddress != "" {
		out.Env = []string{"OTHER=1", "SITE_ADDRESS=" + w.siteAddress}
	}
	return out, w.fail["inspect "+short]
}

func (w *world) Tasks(_ context.Context, name string) ([]docker.Task, error) {
	for _, job := range []string{"migrate", "publish"} {
		if name == w.stack()+"-"+job+"_"+job {
			// The older run stays listed, ahead of the latest.
			older := w.older[job]
			if older == "" {
				older = "complete"
			}
			latest := w.jobs[job]
			if latest == "" {
				latest = "complete"
			}
			return []docker.Task{
				{ID: job + "-old", State: older, JobRun: jobRun - 1},
				{ID: job + "-new", State: latest, JobRun: jobRun, Err: "exit status 7 of " + job},
			}, w.fail["tasks "+job]
		}
	}
	short, s := w.short(name)
	tasks := w.currentOf(short, s)
	for i := range s.old {
		tasks = append(tasks, docker.Task{ID: fmt.Sprint("old", i), State: "running", Since: w.born.Add(skew - time.Hour)})
	}
	return tasks, nil
}

func (w *world) CurrentTasks(ctx context.Context, name string) ([]docker.Task, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	short, s := w.short(name)
	return w.currentOf(short, s), w.fail["tasks "+short]
}

func (w *world) Now(context.Context) (time.Time, error) {
	return time.Now().Add(skew), w.fail["info"]
}

func (w *world) HasImage(_ context.Context, image string) (bool, error) {
	w.lookedFor = append(w.lookedFor, image)
	if err := w.fail["image ls"]; err != nil {
		return false, err
	}
	_, ok := w.images[image]
	return ok, nil
}

func (w *world) ImageLabels(_ context.Context, image string) (map[string]string, error) {
	if err := w.fail["image inspect "+image]; err != nil {
		return nil, err
	}
	labels, ok := w.images[image]
	if !ok {
		return nil, fmt.Errorf("no such image %s", image)
	}
	return maps.Clone(labels), nil
}

func (w *world) TagImage(_ context.Context, image, name string) error {
	w.event("name the image")
	w.tagged = [2]string{image, name}
	return w.fail["tag"]
}

func (w *world) TaskContainer(_ context.Context, _ string) (string, bool, error) {
	return w.jobContainer, w.jobContainer != "", w.fail["ps"]
}

func (w *world) RunningContainers(context.Context, string) ([]string, error) {
	return w.containers, w.fail["running containers"]
}

func (w *world) Logs(_ context.Context, container string, to io.Writer) error {
	w.logsOf = append(w.logsOf, container)
	_, _ = io.WriteString(to, "the job's own last words\n")
	return w.fail["logs"]
}

func (w *world) Exec(_ context.Context, _, _ string, command ...string) (string, error) {
	line := strings.Join(command, " ")
	if command[0] != "caddy" {
		if w.current == "" {
			return "", w.fail["read current"]
		}
		return w.current + "\n", w.fail["read current"]
	}
	_, path, _ := strings.Cut(line, "--config /etc/caddy/")
	name, _, _ := strings.Cut(path, "/")
	w.setName = name
	w.event("reload")
	return "", w.fail["reload"]
}

func (w *world) ExecAsRoot(_ context.Context, _, stdin string, command ...string) (string, error) {
	switch {
	case stdin != "":
		w.event("copy the set")
		w.set = map[string]string{}
		for r := tar.NewReader(strings.NewReader(stdin)); ; {
			header, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return "", err
			}
			body, err := io.ReadAll(r)
			if err != nil {
				return "", err
			}
			w.set[strings.TrimPrefix(header.Name, "./")] = string(body)
		}
		return "", w.fail["copy"]
	case command[0] == "rm":
		w.event("remove the set")
		w.removed = append(w.removed, command[len(command)-1])
		return "", nil
	}
	w.event("point current")
	if err := w.fail["point"]; err != nil {
		return "", err
	}
	w.current = command[len(command)-1]
	return "", nil
}

func (w *world) RunTo(ctx context.Context, _, _ io.Writer, args ...string) error {
	w.event("ask the site")
	w.siteArgs = args
	if w.siteHangs {
		<-ctx.Done()
		return context.Cause(ctx)
	}
	return w.fail["run"]
}

func (w *world) RemoveByForce(ctx context.Context, name string) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	w.removed = append(w.removed, name)
	return nil
}

// Environment.

func (w *world) Stack() string        { return w.stack() }
func (w *world) Backend() string      { return w.stack() + "_backend" }
func (w *world) DeployerName() string { return "nommie-deployer:" + w.environment }

func (w *world) Services(context.Context) (map[string]docker.Replicas, error) {
	w.once("look at the services")
	if w.between("look at the services", "") < w.servicesDown {
		return nil, errDaemon
	}
	out := map[string]docker.Replicas{}
	for name, s := range w.services {
		running := 0
		for _, t := range w.currentOf(name, s) {
			if t.State == "running" {
				running++
			}
		}
		out[name] = docker.Replicas{Running: running, Wanted: s.wanted}
	}
	return out, w.fail["services"]
}

func (w *world) BackendService(context.Context) (docker.Service, bool, error) {
	if err := w.fail["service ls"]; err != nil {
		return docker.Service{}, false, err
	}
	if w.running == nil {
		return docker.Service{}, false, nil
	}
	return *w.running, true, nil
}

func (w *world) MissingSecrets(_ context.Context, names []string) ([]string, error) {
	if err := w.fail["secret ls"]; err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		if slices.Contains(w.missing, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

func (w *world) Values(context.Context) ([]byte, bool, error) {
	if err := w.fail["values"]; err != nil {
		return nil, false, err
	}
	if w.values == nil {
		return nil, false, nil
	}
	var text strings.Builder
	for name, value := range w.values {
		text.WriteString(name + "=" + value + "\n")
	}
	return []byte(text.String()), true, nil
}

func (w *world) SchemaRecord(context.Context, time.Duration) (schema.Record, bool, error) {
	w.event("read the schema record")
	if err := w.fail["schema record"]; err != nil {
		return schema.Record{}, false, err
	}
	if w.record == nil {
		return schema.Record{}, false, nil
	}
	return *w.record, true, nil
}

func (w *world) RecordDeployed(_ context.Context, version, tag string, at time.Time) error {
	w.event("record the deploy")
	w.recorded = version + " " + tag
	if !at.Equal(time.Now()) {
		w.recorded += " at another time"
	}
	return w.fail["record"]
}

func (w *world) SetManual(context.Context) error {
	w.event("hold")
	return w.fail["set manual"]
}
