// Package environment knows what an environment has in the swarm and its
// database, by the names of its configs, services and labels: the lock, the
// stored values, the records of its deploys, a hold and the schema record.
package environment

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// The labels of the backend service.
const (
	// StartedBy is manual when a person deployed the environment, which
	// holds it, and automatic otherwise.
	StartedBy = "nommie.started-by"
	Automatic = "automatic"
	Manual    = "manual"
	// HeldFor is what a version lacks that the poller held the environment
	// for.
	HeldFor = "nommie.held-for"
	// Version is what the running deploy was started as.
	Version = "nommie.version"
)

// AutomaticDeploy is the label, on the container of an automatic deploy, of
// the version it deploys.
const AutomaticDeploy = "nommie.automatic-deploy"

// CommitTime is the label, on a backend's and a deployer's image, of the time
// of the commit it was built from, in seconds.
const CommitTime = "nommie.commit-time"

// Local is the name of local staging, which has no stored values and no
// registry.
const Local = "local"

var nameForm = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ValidName reports whether an environment may have this name.
func ValidName(name string) bool { return nameForm.MatchString(name) }

// Environment is one environment of the swarm that Docker reaches.
type Environment struct {
	Name   string
	docker *docker.Client
}

// New is the environment with this name.
func New(name string, client *docker.Client) *Environment { return &Environment{name, client} }

// Stack is the name of the main stack, which begins the names of its services
// and secrets.
func (e *Environment) Stack() string { return "nommie-" + e.Name }

// Backend is the name of the backend service.
func (e *Environment) Backend() string { return e.Stack() + "_backend" }

// DeployContainer is the name of the last automatic deploy's container.
func (e *Environment) DeployContainer() string { return e.Stack() + "-automatic-deploy" }

// Services lists the services of the main stack by their short names.
func (e *Environment) Services(ctx context.Context) (map[string]docker.Replicas, error) {
	prefix := e.Stack() + "_"
	listed, err := e.docker.Services(ctx, prefix)
	if err != nil {
		return nil, err
	}
	out := map[string]docker.Replicas{}
	for name, replicas := range listed {
		if short, ok := strings.CutPrefix(name, prefix); ok {
			out[short] = replicas
		}
	}
	return out, nil
}

// Service reads a service that exists, by its short name.
func (e *Environment) Service(ctx context.Context, short string) (docker.Service, error) {
	return e.docker.Service(ctx, e.Stack()+"_"+short)
}

// MissingSecrets are those of names that the swarm lacks for the environment.
func (e *Environment) MissingSecrets(ctx context.Context, names []string) ([]string, error) {
	listed, err := e.docker.Secrets(ctx)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, name := range listed {
		have[name] = true
	}
	var missing []string
	for _, name := range names {
		if !have[e.Stack()+"_"+name] {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

// BackendService reads the backend service, when there is one.
func (e *Environment) BackendService(ctx context.Context) (service docker.Service, found bool, err error) {
	listed, err := e.docker.Services(ctx, e.Backend())
	if err != nil {
		return docker.Service{}, false, err
	}
	if _, found := listed[e.Backend()]; !found {
		return docker.Service{}, false, nil
	}
	service, err = e.docker.Service(ctx, e.Backend())
	return service, err == nil, err
}

// SetManual holds the environment as a deploy by a person does. The caller
// holds the lock.
func (e *Environment) SetManual(ctx context.Context) error {
	return e.docker.SetServiceLabels(ctx, e.Backend(), map[string]string{StartedBy: Manual})
}

// Resume lets the environment deploy by itself again: the backend's label
// says automatic, and the poller's reason for a hold goes.
func (e *Environment) Resume(ctx context.Context) error {
	return e.docker.SetServiceLabels(ctx, e.Backend(), map[string]string{StartedBy: Automatic}, HeldFor)
}

// Hold keeps the environment at the version it runs, as a deploy by a person
// does, and says why. The caller holds the lock.
func (e *Environment) Hold(ctx context.Context, reason string) error {
	return e.docker.SetServiceLabels(ctx, e.Backend(), map[string]string{StartedBy: Manual, HeldFor: reason})
}

// Deployed is the record of a deploy that a config holds.
type Deployed struct{ At, Version, Tag string }

func (e *Environment) deployedName() string { return e.Stack() + "_deployed" }

// RecordDeployed records a deploy whose main stack converged, in the place of
// the record before. When it fails that one may be gone: it is not put back,
// since what it names runs no more.
func (e *Environment) RecordDeployed(ctx context.Context, version, tag string, at time.Time) error {
	config, found, err := e.docker.Config(ctx, e.deployedName())
	if err != nil {
		return fmt.Errorf("reading the record before: %w", err)
	}
	var old *docker.Config
	if found {
		old = &config
	}
	line := at.UTC().Format("2006-01-02T15:04:05Z") + " " + version + " " + tag + "\n"
	return e.replace(ctx, e.deployedName(), "the record", old, []byte(line))
}

// DeployerName is the name that the deployer's image of what an environment
// runs has on the host. It is the host's alone, and never pushed.
func (e *Environment) DeployerName() string { return "nommie-deployer:" + e.Name }

// LastDeployed reads the record of the last deploy whose main stack
// converged. A deploy writes it, and a take-down keeps it.
func (e *Environment) LastDeployed(ctx context.Context) (record Deployed, found bool, err error) {
	line, found, err := e.record(ctx, e.deployedName())
	at, rest, _ := strings.Cut(line, " ")
	version, tag, _ := strings.Cut(rest, " ")
	return Deployed{at, version, tag}, found, err
}

// record reads the first line of a config. An empty one is no record.
func (e *Environment) record(ctx context.Context, name string) (line string, found bool, err error) {
	config, _, err := e.docker.Config(ctx, name)
	line, _, _ = strings.Cut(string(config.Data), "\n")
	return line, line != "", err
}

// postgres finds the one running container of the environment's Postgres.
func (e *Environment) postgres(ctx context.Context) (id string, err error) {
	service := e.Stack() + "_postgres"
	ids, err := e.docker.RunningContainers(ctx, service)
	if err != nil {
		return "", fmt.Errorf("listing Postgres's containers: %w", err)
	}
	if len(ids) != 1 {
		return "", fmt.Errorf("%s has not exactly one running container on the daemon's host (%s)", service, strings.Join(ids, " "))
	}
	return ids[0], nil
}
