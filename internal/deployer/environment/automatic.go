package environment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
)

// What the poller keeps of its deploys: the record of the version it last
// started, a config of one line, "<UTC time> <version>", and the container of
// that deploy. Only the poller writes either, and one poller runs.

// Socket mounts the host's Docker socket in a container that runs a deployer.
const Socket = "/var/run/docker.sock:/var/run/docker.sock"

func (e *Environment) automaticName() string { return e.Stack() + "_automatic-deploy" }

// LastAutomatic reads the record of the version the poller last started, and
// has no tag.
func (e *Environment) LastAutomatic(ctx context.Context) (record Deployed, found bool, err error) {
	line, found, err := e.record(ctx, e.automaticName())
	at, version, _ := strings.Cut(line, " ")
	return Deployed{At: at, Version: version}, found, err
}

// ErrRecordUnknown is a record of the last automatic deploy that could not be
// put back as it was: it may name either version, or be gone.
var ErrRecordUnknown = errors.New("the record of the last automatic deploy could not be put right")

// RecordAutomatic records a version as started, in the place of the record
// before. When it fails the record is as it was, unless the error is an
// ErrRecordUnknown.
func (e *Environment) RecordAutomatic(ctx context.Context, version string, at time.Time) error {
	config, found, err := e.docker.Config(ctx, e.automaticName())
	if err != nil {
		return fmt.Errorf("reading the record before: %w", err)
	}
	var old *docker.Config
	if found {
		old = &config
	}
	line := at.UTC().Format("2006-01-02T15:04:05Z") + " " + version + "\n"
	err = e.replace(ctx, e.automaticName(), "the record", old, []byte(line))
	var failed *replaceError
	if !errors.As(err, &failed) {
		return err
	}
	return errors.Join(err, e.putRecordBack(ctx, config.Data))
}

// RestoreAutomatic puts back the record read before a version was recorded,
// or removes the version's when there was none. An error is an
// ErrRecordUnknown.
func (e *Environment) RestoreAutomatic(ctx context.Context, before Deployed, found bool) error {
	if !found {
		return e.putRecordBack(ctx, nil)
	}
	return e.putRecordBack(ctx, []byte(before.At+" "+before.Version+"\n"))
}

// putRecordBack replaces a record of another version, which was written though
// Docker reported a failure: left there, its version would be used up.
func (e *Environment) putRecordBack(ctx context.Context, old []byte) error {
	if _, err := e.putBack(context.WithoutCancel(ctx), e.automaticName(), old, true); err != nil {
		return fmt.Errorf("%w: %w", ErrRecordUnknown, err)
	}
	return nil
}

// AutomaticContainer reads the container of the last automatic deploy.
func (e *Environment) AutomaticContainer(ctx context.Context) (container docker.Container, found bool, err error) {
	return e.docker.Container(ctx, e.DeployContainer())
}

// CreateAutomatic makes the container that deploys a version, by its own
// deployer's image. It is not removed when it ends: its exit code and log say
// how the deploy went.
func (e *Environment) CreateAutomatic(ctx context.Context, image, version string) error {
	return e.docker.Create(ctx, "--name", e.DeployContainer(), "--label", AutomaticDeploy+"="+version,
		"--log-opt", "max-size=10m", "-e", "DEPLOY_STARTED_BY="+Automatic, "-v", Socket,
		"--pull", "never", image, "up", e.Name)
}

// StartAutomatic starts the container that CreateAutomatic made.
func (e *Environment) StartAutomatic(ctx context.Context) error {
	return e.docker.Start(ctx, e.DeployContainer())
}

// RemoveAutomatic removes the container of an automatic deploy that does not
// run.
func (e *Environment) RemoveAutomatic(ctx context.Context) error {
	return e.docker.Remove(ctx, e.DeployContainer())
}

// Pull brings an image to the host.
func (e *Environment) Pull(ctx context.Context, image string) error { return e.docker.Pull(ctx, image) }

func (e *Environment) checkContainer() string { return e.Stack() + "-check" }

// Check asks a version's deployer, by its image, whether the environment has
// what the version needs, and gives what it printed on standard output. Its
// exit code is in a *docker.Error. The container has a fixed name and may
// outlive ctx, or a poller killed outright: RemoveCheck removes it.
func (e *Environment) Check(ctx context.Context, image string) (string, error) {
	return e.docker.Run(ctx, "--rm", "--pull", "never", "--name", e.checkContainer(), "-v", Socket, image, "check", e.Name)
}

// RemoveCheck removes the container of a check, running or not. It ends when
// ctx does.
func (e *Environment) RemoveCheck(ctx context.Context) error {
	return e.docker.RemoveByForce(ctx, e.checkContainer())
}
