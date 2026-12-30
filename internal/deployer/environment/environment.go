// Package environment knows what an environment has in the swarm and its
// database, by the names of its configs, services and labels: the lock, the
// stored values, the records of its deploys, a hold and the schema record.
// deploy/scripts/environment-state writes some of the names too, for the
// scripts that ask Docker themselves.
package environment

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// The labels of the backend service.
const (
	// StartedBy is manual when a person deployed the environment, which
	// holds it, and automatic otherwise.
	StartedBy = "nommie.started-by"
	Automatic = "automatic"
	// HeldFor is what a version lacks that the poller held the environment
	// for.
	HeldFor = "nommie.held-for"
	// Version is what the running deploy was started as.
	Version = "nommie.version"
)

// AutomaticDeploy is the label, on the container of an automatic deploy, of
// the version it deploys.
const AutomaticDeploy = "nommie.automatic-deploy"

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

// Resume lets the environment deploy by itself again: the backend's label
// says automatic, and the poller's reason for a hold goes.
func (e *Environment) Resume(ctx context.Context) error {
	return e.docker.SetServiceLabel(ctx, e.Backend(), StartedBy, Automatic, HeldFor)
}

// Deployed is the record of a deploy that a config holds.
type Deployed struct{ At, Version, Tag string }

// LastDeployed reads the record of the last deploy whose main stack
// converged. A deploy writes it, and a take-down keeps it.
func (e *Environment) LastDeployed(ctx context.Context) (record Deployed, found bool, err error) {
	line, found, err := e.record(ctx, e.Stack()+"_deployed")
	at, rest, _ := strings.Cut(line, " ")
	version, tag, _ := strings.Cut(rest, " ")
	return Deployed{at, version, tag}, found, err
}

// LastAutomatic reads the record of the version the poller last started, and
// has no tag.
func (e *Environment) LastAutomatic(ctx context.Context) (record Deployed, found bool, err error) {
	line, found, err := e.record(ctx, e.Stack()+"_automatic-deploy")
	at, version, _ := strings.Cut(line, " ")
	return Deployed{At: at, Version: version}, found, err
}

// record reads the first line of a config. An empty one is no record.
func (e *Environment) record(ctx context.Context, name string) (line string, found bool, err error) {
	config, _, err := e.docker.Config(ctx, name)
	line, _, _ = strings.Cut(string(config.Data), "\n")
	return line, line != "", err
}

// AutomaticContainer reads the container of the last automatic deploy.
func (e *Environment) AutomaticContainer(ctx context.Context) (container docker.Container, found bool, err error) {
	return e.docker.Container(ctx, e.DeployContainer())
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
