package deployer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/deploy"
	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/images"
	"github.com/robpatriot/nommie/internal/deployer/site"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

const imagesOnHost = "--images-on-host"

// up deploys, or hands over to the deployer of another version, which does.
func up(ctx context.Context, c *call) error {
	onHost := len(c.flags) > 0
	startedBy := c.getenv("DEPLOY_STARTED_BY")
	switch startedBy {
	case environment.Manual, environment.Automatic:
	case "":
		startedBy = environment.Manual
	default:
		return &ended{exitUsage, "up: DEPLOY_STARTED_BY is manual or automatic, not " + startedBy}
	}
	if onHost && startedBy == environment.Automatic {
		return &ended{exitUsage, "up: --images-on-host is for a person alone: it passes over the proof that CI passed"}
	}
	if len(c.args) == 2 {
		v, ok := version.Parse(c.args[1])
		if !ok {
			return &ended{exitUsage, fmt.Sprintf("up: %s is not a version, such as v2027.3.1 or v2027.3.1-rc.2", c.args[1])}
		}
		return handOver(ctx, c, v.String(), onHost)
	}

	settings := deploy.Settings{
		Name: c.args[0], StartedBy: startedBy, Backends: c.getenv("BACKEND_REPLICAS"),
		RecordLimit: recordLimit, Files: os.DirFS("."), Log: c.stderr, Command: "deploy",
	}
	var err error
	if settings.RollbackLimit, err = c.seconds("ROLLBACK_TIMEOUT", 120); err != nil {
		return err
	}
	if settings.PollerLimit, err = c.seconds("POLLER_TIMEOUT", 60); err != nil {
		return err
	}
	if settings.DownLimit, err = c.seconds("DOWN_TIMEOUT", 60); err != nil {
		return err
	}
	reportLimit, err := c.seconds("REPORT_TIMEOUT", 30)
	if err != nil {
		return err
	}
	if settings.Images, err = ownImages(settings.Name); err != nil {
		return err
	}
	variant := environment.Local
	if settings.Name != environment.Local {
		variant = "public"
	}
	if settings.Secrets, err = secretsNamed(variant); err != nil {
		return err
	}
	if settings.Names, err = exampleNames(); err != nil {
		return err
	}
	return deployOwn(ctx, c, settings, onHost, reportLimit)
}

// seconds reads a time limit.
func (c *call) seconds(variable string, unset int) (time.Duration, error) {
	n, err := c.number(variable, unset)
	return time.Duration(n) * time.Second, err
}

// ownImages are the images of the commit this deployer was built from. Their
// tag is the one scripts/build-images gave this image, whatever name its
// container was started under.
func ownImages(name string) (images.Set, error) {
	tag, err := os.ReadFile("built-from")
	if err != nil {
		return images.Set{}, err
	}
	dockerfile, err := os.ReadFile("Dockerfile.caddy")
	if err != nil {
		return images.Set{}, err
	}
	set := images.Set{Tag: strings.TrimSpace(string(tag)), CaddyTag: images.CaddyTag(dockerfile)}
	if name != environment.Local {
		set.Prefix, _, err = publishedImages()
	}
	return set, err
}

var wholeCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func deployOwn(ctx context.Context, c *call, settings deploy.Settings, onHost bool, reportLimit time.Duration) error {
	log := func(format string, args ...any) {
		say(c.stderr, time.Now().Format(time.TimeOnly)+" deploy: "+fmt.Sprintf(format, args...))
	}
	switch {
	case onHost:
		log("--images-on-host: nothing is pulled; every image must be on the host already")
	case settings.Name != environment.Local && wholeCommit.MatchString(settings.Images.Tag):
		if err := settings.Images.Bring(ctx, c.docker, c.credentials(), log); err != nil {
			return err
		}
	}
	env := c.environment()
	settings.Version = startedAs(ctx, c, env, settings.Images.Tag, log)

	id, err := env.TakeLock(ctx, "a deploy of "+settings.Images.Tag)
	if err != nil {
		return lockError(err)
	}
	err = recovered(func() error { return deploy.New(c.docker, env, settings).Run(ctx) })
	if fault := (*panicked)(nil); errors.As(err, &fault) {
		log("%v", err)
	}
	// Released first, so that a report that takes long, or a docker stop that
	// kills the deploy during it, never leaves the lock held.
	releaseLock(ctx, c, env, id)

	code := exitDone
	if stopped := (signalled{}); errors.As(context.Cause(ctx), &stopped) {
		code = stopped.code()
	} else if err != nil {
		code = exitFailed
	}
	report(context.WithoutCancel(ctx), c, env, reportLimit, log, environment.Report{
		StartedBy: settings.StartedBy, ExitCode: code, Tag: settings.Images.Tag, Version: settings.Version,
	})
	if err != nil {
		// Said already.
		return &ended{code: exitFailed}
	}
	return nil
}

// startedAs is the version that the deploy is recorded as, from the name this
// container was started under. The label is informative only, so a deploy whose
// name Docker cannot give still runs.
func startedAs(ctx context.Context, c *call, env *environment.Environment, tag string, log func(string, ...any)) string {
	const unknown = "unknown"
	// Docker sets HOSTNAME to the container's short id, unless --hostname or
	// --network host is given.
	name, err := c.docker.ContainerImage(ctx, c.getenv("HOSTNAME"))
	if err != nil || name == "" {
		log("Docker cannot say what this container was started as: the version is recorded as unknown")
		return unknown
	}
	name, _, _ = strings.Cut(name, "@")
	if name != env.DeployerName() {
		return versionOf(name)
	}
	// The name the last deploy gave its image. The record is of this image only
	// when it names this image's commit.
	last, found, err := env.LastDeployed(ctx)
	if err != nil {
		log("Docker cannot say what was last deployed: the version is recorded as unknown")
		return unknown
	}
	if found && last.Tag == tag {
		return last.Version
	}
	return noVersion
}

const noVersion = "none"

// versionOf is the version that tags the name of an image, or none.
func versionOf(image string) string {
	last := image[strings.LastIndex(image, "/")+1:]
	_, tag, _ := strings.Cut(last, ":")
	if v, ok := version.Parse(tag); ok {
		return v.String()
	}
	return noVersion
}

// report logs how the deploy ended and stores its report, which the admin page
// shows. The line comes before status is asked, which can take the limit, and
// nothing status prints is logged: its rows hold emails, and its standard error
// may point at an earlier deploy's log, which would read as this one's.
func report(ctx context.Context, c *call, env *environment.Environment, limit time.Duration, log func(string, ...any), r environment.Report) {
	outcome := "succeeded"
	if r.ExitCode != exitDone {
		outcome = fmt.Sprintf("failed with exit code %d", r.ExitCode)
	}
	log("%s, started by %s, tag %s, version %s", outcome, r.StartedBy, r.Tag, r.Version)

	var printed bytes.Buffer
	asked, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("no answer within %s", limit))
	defer cancel()
	quiet := *c
	quiet.args, quiet.flags, quiet.stdout, quiet.stderr = []string{env.Name}, nil, &printed, io.Discard
	if err := recovered(func() error { return showStatus(asked, &quiet) }); err != nil {
		if asked.Err() != nil {
			log("the deployer's status did not finish within %s: the report holds what it printed", limit)
		} else {
			log("the deployer's status failed: the report holds what it printed. The deployer's status %s says why", env.Name)
		}
	}
	r.Status = strings.TrimRight(printed.String(), "\n")
	if err := env.StoreReport(ctx, r, limit); err != nil {
		log("the report of this deploy was not stored: %s", strings.Join(strings.Fields(err.Error()), " "))
	}
}

// handOver runs up in a container of the version's deployer, attached, since a
// deployer deploys only its own commit. That deployer takes the lock.
//
// A signal is sent on to the container, whose deploy stops as it would alone.
func handOver(ctx context.Context, c *call, name string, onHost bool) error {
	log := func(format string, args ...any) {
		say(c.stderr, time.Now().Format(time.TimeOnly)+" deployer: "+fmt.Sprintf(format, args...))
	}
	env := c.environment()
	image := "nommie-deployer:" + name
	if env.Name != environment.Local {
		prefix, _, err := publishedImages()
		if err != nil {
			return err
		}
		image = prefix + image
	}
	switch {
	case onHost:
		log("--images-on-host: nothing is pulled; %s must be on the host already", image)
	case env.Name != environment.Local:
		if err := c.docker.Pull(ctx, image); err != nil {
			return fmt.Errorf("%s cannot be pulled: nothing was started: %w", image, err)
		}
	}
	container := env.Stack() + "-up"
	args := []string{"--rm", "--pull", "never", "--name", container, "-v", environment.Socket}
	for _, variable := range []string{"BACKEND_REPLICAS", "DEPLOY_STARTED_BY", "REGISTRY_USER", "REGISTRY_PASSWORD"} {
		// By name alone, so that no value shows in the command's arguments.
		if c.isSet(variable) {
			args = append(args, "-e", variable)
		}
	}
	args = append(args, image, "up", env.Name)
	if onHost {
		args = append(args, imagesOnHost)
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	log("handing over to %s", image)

	over := make(chan error, 1)
	go func() {
		over <- recovered(func() error { return c.docker.RunTo(context.WithoutCancel(ctx), c.stdout, c.stderr, args...) })
	}()
	return handedOver{exitCode(waitFor(ctx, c, container, over))}
}

// waitFor waits for the container's end, and sends a signal on to it, again
// until it is there to take it: one may come while it is still being made.
func waitFor(ctx context.Context, c *call, container string, over <-chan error) error {
	select {
	case err := <-over:
		return err
	case <-ctx.Done():
	}
	name := "TERM"
	if stopped := (signalled{}); errors.As(context.Cause(ctx), &stopped) && stopped.signal == syscall.SIGINT {
		name = "INT"
	}
	ctx = context.WithoutCancel(ctx)
	for c.docker.Signal(ctx, container, name) != nil {
		again := time.NewTimer(200 * time.Millisecond)
		select {
		case err := <-over:
			again.Stop()
			return err
		case <-again.C:
		}
	}
	return <-over
}

// exitCode is that of a docker command, or 1 for one that did not run.
func exitCode(err error) int {
	if err == nil {
		return exitDone
	}
	if failed := (*docker.Error)(nil); errors.As(err, &failed) {
		return failed.Code
	}
	return exitFailed
}

// down takes a site down (deploy.Down) under the environment's lock. With
// LOCK_ID set the caller holds it already, and none is taken.
func down(ctx context.Context, c *call) error {
	limit, err := c.seconds("DOWN_TIMEOUT", 60)
	if err != nil {
		return err
	}
	takeDown := func(env *environment.Environment) error {
		return deploy.New(c.docker, env, deploy.Settings{
			Name: env.Name, DownLimit: limit, Log: c.stderr, Command: "down",
		}).Down(ctx)
	}
	if c.getenv("LOCK_ID") != "" {
		return takeDown(c.environment())
	}
	return withLock(ctx, c, "down", takeDown)
}

// askSite is a deploy's last question, run in a container of this image on the
// host's network (package site).
//
// Caddy may just have been replaced, and on a first deploy of a public name it
// waits for the DNS challenge before it has a certificate. A site that answers
// sooner ends the wait at once.
func askSite(ctx context.Context, c *call) error {
	log := func(text string) { say(c.stderr, time.Now().Format(time.TimeOnly)+" deploy: "+text) }
	log("asking " + c.args[0])
	if err := site.Ask(ctx, c.args[0], 180*time.Second); err != nil {
		return err
	}
	log("the site answers")
	return nil
}

// monitoring puts the script deploy/scripts/monitoring in this program's place,
// so that signals reach it. It returns only when that fails.
func monitoring(args, environ []string) error {
	const script = "scripts/monitoring"
	return fmt.Errorf("%s: %w", script, syscall.Exec(script, append([]string{script}, args...), environ))
}
