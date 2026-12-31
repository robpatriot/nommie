// Package deploy deploys one commit's images, which are on the host already, to
// an environment's stacks, in order, and stops at the first step that fails. It
// takes a site down too. The caller holds the environment's lock.
//
// The steps:
//
//  0. Render every stack and look for every secret and image they name, so that
//     a fault in a value or a missing secret stops the deploy before it changes
//     anything, and work out the order from the commit times of the backend's
//     image running now and of the target's.
//  1. Make the edge network, which Caddy shares with the backends, when it is
//     missing, and read its range, the one the backends trust a proxy on. On a
//     first deploy, or the first since the site was taken down, make the main
//     stack with no backend, so that Postgres and its network exist.
//  2. Wait until Postgres is running and healthy.
//  3. Check that the schema the migration would leave serves the backend running
//     now and the target (package schema). A deploy that fails the check is
//     refused, and a main stack made at step 1 is taken down again. Then
//     Postgres alone, and wait until it has settled: a backend that starts while
//     Postgres is being replaced exits, and Swarm would roll the backends back.
//     Then the migration.
//  4. The main stack, and wait until its services have converged. Swarm rolls
//     back an update that fails, and the deploy waits for that to end, then
//     fails. Then the deployer's image is named after the environment and the
//     deploy recorded, and Caddy reloads its files.
//  5. The publish step.
//  6. Ask the site, through Caddy, for its page and for one call of the API.
//  7. Where the environment polls, wait until its poller runs. The poller is
//     optional: step 4 passes over it, so that one that does not start never
//     keeps the front end from being published.
//
// A rollback, to a commit older than the one running, swaps steps 4 and 5, so
// that no page is newer than the backend that answers it. The migration still
// runs first, so that one that fails leaves everything as it was; an older
// migration changes nothing in a newer schema.
//
// The one-shot steps are replicated jobs, each in a stack of its own: a `docker
// stack deploy` runs every job in the stack again beside every service's update,
// so a job in the main stack would run during the backends' update, not before
// or after it. Deploying a job's stack is how it is run again.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/images"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/values"
)

// Docker is what a deploy asks and changes of the swarm. *docker.Client is one,
// and says what each method does.
type Docker interface {
	RenderStack(ctx context.Context, vars []string, files ...string) error
	DeployStack(ctx context.Context, vars []string, stack string, prune bool, files ...string) error
	Stacks(ctx context.Context) ([]string, error)
	RemoveStack(ctx context.Context, name string) error

	HasNetwork(ctx context.Context, name string) (bool, error)
	NetworkRanges(ctx context.Context, name string) ([]string, error)
	CreateNetwork(ctx context.Context, name, stack string) error
	RemoveNetwork(ctx context.Context, name string) error

	Service(ctx context.Context, name string) (docker.Service, error)
	Tasks(ctx context.Context, service string) ([]docker.Task, error)
	CurrentTasks(ctx context.Context, service string) ([]docker.Task, error)
	Now(ctx context.Context) (time.Time, error)

	HasImage(ctx context.Context, image string) (bool, error)
	ImageLabels(ctx context.Context, image string) (map[string]string, error)
	TagImage(ctx context.Context, image, name string) error

	TaskContainer(ctx context.Context, task string) (id string, found bool, err error)
	RunningContainers(ctx context.Context, service string) ([]string, error)
	Logs(ctx context.Context, container string, to io.Writer) error
	Exec(ctx context.Context, container, stdin string, command ...string) (string, error)
	ExecAsRoot(ctx context.Context, container, stdin string, command ...string) (string, error)
	RunTo(ctx context.Context, stdout, stderr io.Writer, args ...string) error
	RemoveByForce(ctx context.Context, name string) error
}

// Environment is what a deploy asks and changes of its environment.
// *environment.Environment is one.
type Environment interface {
	Stack() string
	Backend() string
	DeployerName() string
	Services(ctx context.Context) (map[string]docker.Replicas, error)
	BackendService(ctx context.Context) (service docker.Service, found bool, err error)
	MissingSecrets(ctx context.Context, names []string) ([]string, error)
	Values(ctx context.Context) (stored []byte, found bool, err error)
	SchemaRecord(ctx context.Context, limit time.Duration) (record schema.Record, found bool, err error)
	RecordDeployed(ctx context.Context, version, tag string, at time.Time) error
	SetManual(ctx context.Context) error
}

// Settings are what is deployed, and how.
type Settings struct {
	// Name is the environment's.
	Name string
	// Images are the commit's.
	Images images.Set
	// Version is what the deploy was started as: a version's name, none or
	// unknown. StartedBy is environment.Manual or Automatic: a deploy by a
	// person holds the environment until the deployer's resume.
	Version, StartedBy string
	// Backends is the caller's number of backends, which counts for local
	// staging alone.
	Backends string
	// Secrets are the names of the secrets that the environment's stacks use,
	// and Names the variables a public one stores.
	Secrets, Names []string
	// RollbackLimit is the wait for a rollback from when the first is seen, so
	// that the lock is not released while Swarm still restores a service.
	RollbackLimit time.Duration
	// PollerLimit is the wait for the poller, RecordLimit that of each question
	// for the schema record, and DownLimit that of a take-down.
	PollerLimit, RecordLimit, DownLimit time.Duration
	// Files is the folder deploy/.
	Files fs.FS
	// Log is given a line for each message, which Command begins.
	Log     io.Writer
	Command string
}

// Deploy is one deploy, or one take-down.
type Deploy struct {
	Settings
	docker Docker
	env    Environment

	// stored are a public environment's values.
	stored map[string]string
	// vars are what the stacks take, by name.
	vars map[string]string
	// rollback says that the target's commit is older than the running one's,
	// and running is the image that runs now, when there is one.
	rollback bool
	running  string
}

// New makes a deploy.
func New(client Docker, env Environment, settings Settings) *Deploy {
	return &Deploy{Settings: settings, docker: client, env: env}
}

const (
	// stepLimit is how long a step may take. One that has not finished by then
	// has failed: an image that is missing, for one, leaves its task pending for
	// ever.
	stepLimit = 120 * time.Second
	between   = time.Second
)

// errSaid is a failure that has been logged.
var errSaid = errors.New("the deploy failed")

// Run deploys. It logs why it failed, unless ctx has ended, which is then why.
func (d *Deploy) Run(ctx context.Context) error {
	err := d.run(ctx)
	if err != nil && ctx.Err() == nil && !errors.Is(err, errSaid) {
		d.log("%v", err)
	}
	return err
}

func (d *Deploy) run(ctx context.Context) error {
	if err := d.prepare(ctx); err != nil {
		return err
	}
	if err := d.check(ctx); err != nil {
		return err
	}
	target, running, err := d.compare(ctx)
	if err != nil {
		return err
	}
	if err := d.edge(ctx); err != nil {
		return err
	}
	made, err := d.firstStack(ctx)
	if err != nil {
		return err
	}
	if err := d.postgresRuns(ctx); err != nil {
		return err
	}
	if err := d.serves(ctx, target, running); err != nil {
		return d.refuse(ctx, made, err)
	}

	if err := d.updatePostgres(ctx); err != nil {
		return err
	}
	if err := d.job(ctx, "migrate"); err != nil {
		return err
	}
	publish := func() error { return d.job(ctx, "publish") }
	main := func() error { return d.updateMain(ctx) }
	steps := []func() error{main, publish}
	if d.rollback {
		steps = []func() error{publish, main}
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	if err := d.askSite(ctx); err != nil {
		return err
	}
	if d.polls() {
		if err := d.pollerRuns(ctx); err != nil {
			return err
		}
	}
	d.log("deployed %s", d.Images.Tag)
	return nil
}

func (d *Deploy) local() bool { return d.Name == environment.Local }

// variant names the environment's file of differences. Local staging has its
// own; every other name is a public environment.
func (d *Deploy) variant() string {
	if d.local() {
		return environment.Local
	}
	return "public"
}

// polls says whether the environment polls. Local staging stores no values.
func (d *Deploy) polls() bool { return d.stored["SITE_DEPLOYS"] == "poll" }

// prepare reads the stored values, and sets what the stacks take.
func (d *Deploy) prepare(ctx context.Context) error {
	backends := d.Backends
	if !d.local() {
		text, found, err := d.env.Values(ctx)
		if err != nil {
			return fmt.Errorf("reading the values stored for %s: %w", d.Name, err)
		}
		if !found {
			return fmt.Errorf("no values are stored for %s: store them with the deployer's values %s set", d.Name, d.Name)
		}
		d.stored = values.Stored(string(text), d.Names)
		if faults := values.Faults(d.stored, d.Names); len(faults) > 0 {
			var quoting []string
			for _, fault := range faults {
				quoting = append(quoting, fault.Quoting)
			}
			return fmt.Errorf("the values stored for %s are not complete: %s. Store them again with the deployer's values %s set",
				d.Name, strings.Join(quoting, " "), d.Name)
		}
		// Not refused: the poller of a version that does not know SITE_BACKENDS
		// passes one, and a version whose automatic deploy fails is not tried
		// again.
		if backends != "" {
			d.log("BACKEND_REPLICAS is ignored: the stored SITE_BACKENDS says how many backends %s runs", d.Name)
		}
		backends = d.stored["SITE_BACKENDS"]
	}
	if backends == "" {
		backends = "1"
	}
	list, err := fs.ReadFile(d.Files, "Dockerfile.upstream")
	if err != nil {
		return err
	}
	postgres, found := stack.Upstream(string(list), "postgres")
	if !found {
		return errors.New("no image postgres in Dockerfile.upstream")
	}
	poller := "0"
	if d.polls() {
		poller = "1"
	}
	d.vars = map[string]string{
		"STACK": d.env.Stack(), "DEPLOY_ENVIRONMENT": d.Name,
		"IMAGE_PREFIX": d.Images.Prefix, "IMAGE_TAG": d.Images.Tag, "CADDY_TAG": d.Images.CaddyTag,
		"POSTGRES_IMAGE":    postgres,
		"DEPLOY_STARTED_BY": d.StartedBy, "DEPLOY_VERSION": d.Version,
		"BACKEND_REPLICAS": backends, "POLLER_REPLICAS": poller,
		// Until the edge network is there the stacks are only rendered, with a
		// range kept for examples.
		"EDGE_SUBNET": "192.0.2.0/24",
	}
	for name, value := range d.stored {
		d.vars[name] = value
	}
	return nil
}

// environ is what the stacks take, with some of it replaced, as NAME=value.
func (d *Deploy) environ(replaced ...string) []string {
	var out []string
	for name, value := range d.vars {
		out = append(out, name+"="+value)
	}
	return append(out, replaced...)
}

func (d *Deploy) mainFiles() []string {
	return []string{"postgres.yaml", "stack.yaml", "stack." + d.variant() + ".yaml"}
}

// jobFiles are a job's file and, when it has one, its file of differences.
func (d *Deploy) jobFiles(name string) []string {
	files := []string{name + ".yaml"}
	if differences := name + "." + d.variant() + ".yaml"; d.has(differences) {
		files = append(files, differences)
	}
	return files
}

func (d *Deploy) has(file string) bool {
	_, err := fs.Stat(d.Files, file)
	return err == nil
}

// check renders the stacks and looks for every secret they name and for this
// project's images, and reports every fault it finds. Swarm pulls Postgres from
// Docker Hub itself.
func (d *Deploy) check(ctx context.Context) error {
	var faults []error
	for _, s := range []struct {
		name  string
		files []string
	}{
		{"main", d.mainFiles()},
		{"migrate", d.jobFiles("migrate")},
		{"publish", d.jobFiles("publish")},
	} {
		if err := d.docker.RenderStack(ctx, d.environ(), s.files...); err != nil {
			faults = append(faults, fmt.Errorf("the %s stack does not render: %w", s.name, err))
		}
	}
	missing, err := d.env.MissingSecrets(ctx, d.Secrets)
	if err != nil {
		faults = append(faults, fmt.Errorf("the secrets cannot be looked for: %w", err))
	}
	if len(missing) > 0 {
		for i, name := range missing {
			missing[i] = d.env.Stack() + "_" + name
		}
		faults = append(faults, fmt.Errorf("secrets missing: %s", strings.Join(missing, " ")))
	}
	wanted := d.Images.Published()
	if d.local() {
		wanted = append(wanted, d.Images.FakeIDP())
	}
	missing = nil
	for _, image := range wanted {
		has, err := d.docker.HasImage(ctx, image)
		if err != nil {
			faults = append(faults, fmt.Errorf("the images on the host cannot be looked for: %w", err))
			break
		}
		if !has {
			missing = append(missing, image)
		}
	}
	if len(missing) > 0 {
		faults = append(faults, fmt.Errorf("images missing on the host: %s", strings.Join(missing, " ")))
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	for _, fault := range faults {
		d.log("%v", fault)
	}
	if len(faults) > 0 {
		return errSaid
	}
	return nil
}

func refusal(format string, args ...any) error {
	return fmt.Errorf("refused, and nothing changed: "+format, args...)
}

// compare reads what the target's image says of its schema and the backend that
// runs now, and decides the order of the steps.
//
// The backend is read from the service and not the site, so that it is known
// when the site is down. A first deploy has none, and nothing to compare; nor
// has a service with no replica, as a first deploy that failed leaves.
func (d *Deploy) compare(ctx context.Context) (target schema.Record, running *schema.Backend, err error) {
	image := d.Images.Backend()
	labels, err := d.docker.ImageLabels(ctx, image)
	if err != nil {
		return target, nil, refusal("the labels of %s cannot be read: %w", image, err)
	}
	target, whole := environment.BuildRecord(labels, d.Images.Tag)
	if !whole {
		return target, nil, refusal("%s carries no record of the versions its schema serves: it was built before images had one, or not by scripts/build-images", image)
	}
	service, found, err := d.env.BackendService(ctx)
	if err != nil {
		return target, nil, refusal("Docker cannot be asked what runs: %w", err)
	}
	if !found || service.Replicas != nil && *service.Replicas == 0 {
		return target, nil, nil
	}
	d.running, _, _ = strings.Cut(service.Image, "@")
	labels, err = d.docker.ImageLabels(ctx, d.running)
	if err != nil {
		return target, nil, refusal("the commit time of %s, which runs now, cannot be read: %w", d.running, err)
	}
	backend, whole := schema.ParseBackend(d.running[strings.LastIndex(d.running, ":")+1:] + " " + labels[environment.CommitTime])
	if !whole {
		return target, nil, refusal("%s, which runs now, carries no commit time, so nothing shows that it can run on the schema of %s", d.running, d.Images.Tag)
	}
	if d.rollback = isRollback(backend.CommitTime, target.CommitTime); d.rollback {
		d.log("rollback from %s: publishing before the backends are replaced", d.running)
	}
	return target, &backend, nil
}

// isRollback compares the commit times of the backend running and the target.
// main is linear and only GitHub commits to it, by squash, so the order of the
// times is the order of the commits, and neither side needs the history.
func isRollback(running, target int64) bool { return target < running }

// edge makes the edge network when it is missing, and reads its range. The
// network belongs to the main stack, but the stack's own deploy cannot make it:
// the backends' definition holds its range, which Swarm chooses as the network is
// made.
func (d *Deploy) edge(ctx context.Context) error {
	name := d.env.Stack() + "_edge"
	has, err := d.docker.HasNetwork(ctx, name)
	if err != nil {
		return err
	}
	if !has {
		if err := d.docker.CreateNetwork(ctx, name, d.env.Stack()); err != nil {
			return fmt.Errorf("the network %s cannot be made: %w", name, err)
		}
	}
	var ranges []string
	_, err = wait(ctx, 10*time.Second, func() (bool, error) {
		ranges, err = d.docker.NetworkRanges(ctx, name)
		return len(ranges) > 0, err
	})
	if err != nil {
		return err
	}
	if len(ranges) != 1 {
		return fmt.Errorf("the network %s has not exactly one address range (%s)", name, strings.Join(ranges, " "))
	}
	d.vars["EDGE_SUBNET"] = ranges[0]
	return nil
}

// firstStack makes the main stack with no backend when none is up.
func (d *Deploy) firstStack(ctx context.Context) (made bool, err error) {
	up, err := d.docker.HasNetwork(ctx, d.env.Stack()+"_default")
	if err != nil || up {
		return false, err
	}
	d.log("no stack is up: creating %s, with no backend until the migration has run", d.env.Stack())
	return true, d.docker.DeployStack(ctx, d.environ("BACKEND_REPLICAS=0"), d.env.Stack(), true, d.mainFiles()...)
}

// postgresRuns waits until Postgres is running and healthy: Swarm counts a task
// as running only once its health check passes. A Docker that does not answer is
// asked again: one failed question would leave a first deploy's stack half made.
func (d *Deploy) postgresRuns(ctx context.Context) error {
	var replicas docker.Replicas
	var unanswered error
	runs, err := wait(ctx, stepLimit, func() (bool, error) {
		var services map[string]docker.Replicas
		if services, unanswered = d.env.Services(ctx); unanswered != nil {
			return false, nil
		}
		var found bool
		replicas, found = services["postgres"]
		return found && replicas.Running == replicas.Wanted, nil
	})
	if err != nil {
		return err
	}
	if !runs && unanswered != nil {
		return fmt.Errorf("whether %s_postgres runs is not known after %s: %w", d.env.Stack(), stepLimit, unanswered)
	}
	if !runs {
		return fmt.Errorf("%s_postgres is not running within %s (%d/%d)", d.env.Stack(), stepLimit, replicas.Running, replicas.Wanted)
	}
	return nil
}

// serves says whether the schema that the migration would leave serves the
// backend running now and the target.
func (d *Deploy) serves(ctx context.Context, target schema.Record, running *schema.Backend) error {
	record, found, err := d.env.SchemaRecord(ctx, d.RecordLimit)
	if err != nil {
		return refusal("the schema record cannot be read from the database: %w", err)
	}
	var stored *schema.Record
	if found {
		stored = &record
	}
	verdict := schema.Serves(d.Name, running, target, stored)
	if !verdict.Allowed {
		return refusal("%s", verdict.Refusal)
	}
	for _, warning := range verdict.Warnings {
		d.log("warning: %s", warning)
	}
	return nil
}

// refuse ends a deploy that the schema cannot be shown to serve. A main stack
// made for the check is removed: left there, its backend service would name a
// version that never ran.
func (d *Deploy) refuse(ctx context.Context, made bool, why error) error {
	if ctx.Err() == nil {
		d.log("%v", why)
	}
	if made {
		// Also when a signal ended the check.
		d.log("taking down what was started for the check")
		if err := d.Down(context.WithoutCancel(ctx)); err != nil {
			d.log("%s could not be taken down: %v", d.env.Stack(), err)
		}
	}
	if ctx.Err() != nil {
		return why
	}
	return errSaid
}

// updatePostgres deploys Postgres alone and waits until it has settled. It is
// replaced only when its definition changed. Without prune, a deploy of its file
// leaves the stack's other services as they are.
func (d *Deploy) updatePostgres(ctx context.Context) error {
	if err := d.docker.DeployStack(ctx, d.environ(), d.env.Stack(), false, "postgres.yaml"); err != nil {
		return err
	}
	service := d.env.Stack() + "_postgres"
	found, err := d.converge(ctx, []string{service})
	if err != nil {
		return err
	}
	if found.failed {
		return fmt.Errorf("the update of %s failed: nothing after it was run", service)
	}
	return nil
}

// updateMain deploys the main stack and waits until it has converged, then
// records the deploy and reloads Caddy. A service whose update failed is rolled
// back by Swarm to its definition before the deploy, or, where the rollback
// itself failed, left paused with its old tasks serving.
func (d *Deploy) updateMain(ctx context.Context) error {
	d.log("updating %s to %s with %s backend(s)", d.env.Stack(), d.Images.Tag, d.vars["BACKEND_REPLICAS"])
	if err := d.docker.DeployStack(ctx, d.environ(), d.env.Stack(), true, d.mainFiles()...); err != nil {
		if d.StartedBy == environment.Manual {
			err = errors.Join(err, d.holdAfterRefusal(ctx))
		}
		return err
	}
	services, err := d.env.Services(ctx)
	if err != nil {
		return err
	}
	var names []string
	for short := range services {
		if short != "poller" {
			names = append(names, d.env.Stack()+"_"+short)
		}
	}
	if len(names) == 0 {
		return fmt.Errorf("%s has no services", d.env.Stack())
	}
	found, err := d.converge(ctx, names)
	if err != nil {
		return err
	}
	if !found.failed {
		if err := d.record(ctx); err != nil {
			return err
		}
		return d.reloadCaddy(ctx)
	}
	if d.StartedBy == environment.Manual {
		if err := d.holdAfterFailure(ctx); err != nil {
			return err
		}
	}
	if d.rollback && found.wentBack(d.env.Backend()) {
		d.log("the front end of %s is published, while the backends run %s, the image they ran before", d.Images.Tag, d.running)
	}
	return errSaid
}

// record names this deploy's deployer image after the environment, and records
// the deploy. The name lets an operator run the deployer of what was deployed
// with no version to hand; the record tells that deployer the version it is of,
// since the name does not, and outlives a take-down. A later step that fails
// leaves both, since the backends run this version.
func (d *Deploy) record(ctx context.Context) error {
	if err := d.docker.TagImage(ctx, d.Images.Deployer(), d.env.DeployerName()); err != nil {
		return fmt.Errorf("%s cannot be named %s: %w", d.Images.Deployer(), d.env.DeployerName(), err)
	}
	if err := d.env.RecordDeployed(ctx, d.Version, d.Images.Tag, time.Now()); err != nil {
		return fmt.Errorf("the deploy cannot be recorded: %w", err)
	}
	return nil
}

func (d *Deploy) held() { d.log("%s is held: the deployer's resume %s lifts the hold", d.Name, d.Name) }

// holdAfterFailure keeps the environment held after a deploy by a person whose
// update failed: the poller must not act on its own while a person sees to the
// failure. A rollback restores the label of the deploy before, so it is set
// again.
func (d *Deploy) holdAfterFailure(ctx context.Context) error {
	service, err := d.docker.Service(ctx, d.env.Backend())
	if err != nil {
		return err
	}
	return d.hold(ctx, service, holdFor(service.UpdateState))
}

func (d *Deploy) hold(ctx context.Context, service docker.Service, how hold) error {
	switch how {
	case setLabel:
		if err := d.env.SetManual(ctx); err != nil {
			return err
		}
		d.held()
	case heldAlready:
		d.held()
	case leftToSwarm:
		d.log("%s may not be held: %s is %s, and its label is left to Swarm. The deployer's status %s says whether it is held",
			d.Name, d.env.Backend(), service.UpdateState, d.Name)
	}
	return nil
}

// holdAfterRefusal keeps the environment held after a deploy by a person whose
// main stack Docker did not take whole. A backend that is not labelled manual
// was not reached, so its label can be set as holdFor says. One that is may have
// just been given this deploy's definition, before Swarm shows an update: to set
// its label then would make that definition the one a rollback restores. A
// paused update that is not labelled manual is an earlier deploy's, which
// setting the label would resume.
func (d *Deploy) holdAfterRefusal(ctx context.Context) error {
	service, err := d.docker.Service(ctx, d.env.Backend())
	if err != nil {
		return fmt.Errorf("%s may not be held: %w", d.Name, err)
	}
	if service.Labels[environment.StartedBy] != environment.Manual {
		how := holdFor(service.UpdateState)
		if how == heldAlready {
			how = leftToSwarm
		}
		return d.hold(ctx, service, how)
	}
	d.log("%s may not be held: an update of %s may be starting. The deployer's status %s says whether it is held",
		d.Name, d.env.Backend(), d.Name)
	return nil
}

type hold int

const (
	setLabel hold = iota
	heldAlready
	leftToSwarm
)

// holdFor says how a backend is held whose update stands at state. Setting a
// label is an update of the service to Swarm, which would resume a paused update
// or rollback, turn a rollback under way into an update, and make the definition
// of an update under way the one a later rollback restores. So it is set only on
// a backend that has settled. A paused one still has this deploy's definition,
// whose label is manual already. One whose update or rollback is under way may
// end restored to the label of the deploy before.
func holdFor(state string) hold {
	switch state {
	case "", "completed", "rollback_completed":
		return setLabel
	case "paused":
		return heldAlready
	}
	return leftToSwarm
}

// askSite asks the site from a container of the deployer's image on the network
// of the daemon's host, where 127.0.0.1 is that host whether the deploy runs
// there, in a container or on another machine, and the request goes through the
// port the host publishes. The address is read from the Caddy service as
// deployed, so that it is written in one place.
func (d *Deploy) askSite(ctx context.Context) error {
	caddy := d.env.Stack() + "_caddy"
	service, err := d.docker.Service(ctx, caddy)
	if err != nil {
		return err
	}
	address := ""
	for _, entry := range service.Env {
		if value, ok := strings.CutPrefix(entry, "SITE_ADDRESS="); ok {
			address = value
		}
	}
	if address == "" {
		return fmt.Errorf("no SITE_ADDRESS on %s", caddy)
	}
	name := fmt.Sprintf("%s-ask-site-%d", d.env.Stack(), time.Now().UnixNano())
	err = d.docker.RunTo(ctx, d.Log, d.Log, "--rm", "--init", "--network", "host", "--pull", "never", "--name", name,
		d.Images.Deployer(), "ask-site", address)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		// Ending the command leaves its container running.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = d.docker.RemoveByForce(ctx, name)
		return err
	}
	return fmt.Errorf("the site was not shown to answer: %w", err)
}

// pollerRuns waits until the poller runs with no update under way: it has no
// health check and starts in seconds, so a minute without it is a fault, not a
// slow start. It fails at once when Swarm rolled its update back, since the
// poller restored then runs the version before, or left it paused.
func (d *Deploy) pollerRuns(ctx context.Context) error {
	name := d.env.Stack() + "_poller"
	runs, err := wait(ctx, d.PollerLimit, func() (bool, error) {
		service, err := d.docker.Service(ctx, name)
		if err != nil {
			return false, err
		}
		switch service.UpdateState {
		case "", "completed":
			services, err := d.env.Services(ctx)
			replicas, found := services["poller"]
			return found && replicas.Running == replicas.Wanted, err
		case "updating", "rollback_started":
			return false, nil
		}
		return false, fmt.Errorf("the site runs %s, but the update of %s ended %s: %s. No new version will be deployed by itself: docker service ps %s says why",
			d.Images.Tag, name, service.UpdateState, service.UpdateMessage, name)
	})
	if err != nil {
		return err
	}
	if !runs {
		return fmt.Errorf("the site runs %s, but the poller is not running, so no new version will be deployed by itself: docker service ps %s says why",
			d.Images.Tag, name)
	}
	return nil
}

func (d *Deploy) log(format string, args ...any) {
	_, _ = fmt.Fprintf(d.Log, "%s %s: %s\n", time.Now().Format(time.TimeOnly), d.Command, fmt.Sprintf(format, args...))
}
