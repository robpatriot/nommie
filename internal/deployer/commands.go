package deployer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/monitoring"
	"github.com/robpatriot/nommie/internal/deployer/poller"
	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/status"
	"github.com/robpatriot/nommie/internal/deployer/values"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// commands are every command: those that help describes, the one a deploy runs
// in a container, and in scripts.go those for scripts alone.
func commands() []command {
	return append([]command{
		{name: "up", params: "<environment> [<version>] [--images-on-host]", min: 1, max: 2, flags: []string{imagesOnHost}, ofEnvironment: true, run: up},
		{name: "down", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: down},
		{name: "ask-site", params: "<address>", min: 1, max: 1, run: askSite},
		{name: "status", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: showStatus},
		{name: "check", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: check},
		{name: "values", params: "<environment> show | set < <file>", min: 2, max: 2, ofEnvironment: true, run: valuesCommand},
		{name: "resume", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: resume},
		{name: "unlock", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: unlock},
		{name: "poll", params: "<environment> [--once]", min: 1, max: 1, flags: []string{"--once"}, ofEnvironment: true, run: poll},
		{name: "monitoring", params: monitoringParams, min: 2, max: math.MaxInt, ofEnvironment: true, hangup: true, run: monitoringCommand},
	}, scriptCommands()...)
}

// showStatus says where the environment stands, as package status describes.
// It takes no lock and changes nothing. After a failed automatic deploy it
// also says, on standard error, how to read that deploy's log.
//
// REGISTRY_TIMEOUT is how many seconds the registry is given, 15 when unset.
func showStatus(ctx context.Context, c *call) error {
	limit, err := c.number("REGISTRY_TIMEOUT", 15)
	if err != nil {
		return err
	}
	from := status.Source{RegistryLimit: time.Duration(limit) * time.Second, Credentials: c.credentials()}
	if from.Page, err = c.page(); err != nil {
		// It costs what the registry would have said, and no other line.
		c.log("%v", err)
	}
	env := c.environment()
	variant := "public"
	if env.Name == environment.Local {
		variant = environment.Local
	}
	if from.Secrets, err = secretsNamed(variant); err != nil {
		return err
	}
	if from.Names, err = exampleNames(); err != nil {
		return err
	}
	public, err := os.ReadFile("stack.public.yaml")
	if err != nil {
		return err
	}
	from.Settings = stack.Settings(string(public))
	if _, from.Image, err = publishedImages(); err != nil {
		return err
	}

	facts := status.Gather(ctx, env, from, func(err error) {
		if ctx.Err() == nil {
			c.log("%v", err)
		}
	})
	lines, failed := facts.Lines()
	if err := c.print(ctx, strings.Join(lines, "\n")+"\n"); err != nil {
		return err
	}
	if failed {
		c.log("the log of that deploy: docker logs %s", env.DeployContainer())
	}
	return nil
}

// secretsNamed are the secrets that the stacks name, each file as itself and
// as its variant, public or local.
func secretsNamed(variant string) ([]string, error) {
	var texts []string
	for _, name := range []string{"postgres", "stack", "migrate", "publish"} {
		for _, file := range []string{name + ".yaml", name + "." + variant + ".yaml"} {
			text, err := os.ReadFile(file)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			texts = append(texts, string(text))
		}
	}
	return stack.Secrets(texts...), nil
}

// publishedImages reads the file registry: what the names of the published
// images begin with, and the backend's, whose tags name the versions.
func publishedImages() (prefix string, backend registry.Image, err error) {
	host, err := os.ReadFile("registry")
	if err != nil {
		return "", registry.Image{}, err
	}
	prefix = strings.TrimSpace(string(host)) + "/"
	backend, ok := registry.ParseImage(prefix + "nommie-backend")
	if !ok {
		return "", registry.Image{}, errors.New("the file registry names no registry")
	}
	return prefix, backend, nil
}

func exampleNames() ([]string, error) {
	example, err := os.ReadFile("public.env.example")
	return values.Names(string(example)), err
}

// check says whether a public environment has what this commit's deploy needs
// of it, each fault as a line on standard output. It takes no lock and
// changes nothing.
//
// The poller of another version runs it, in a container of this commit's
// deployer, before it starts this commit's deploy (package poller). So the command, the exit codes and what is printed are an interface between
// versions: a poller already running reads them as they were when it was
// built. It logs standard error too, so no stored value may be printed there
// either. A deployer from before this command answers it with 2.
func check(ctx context.Context, c *call) error {
	env := c.environment()
	if env.Name == environment.Local {
		return &ended{exitUsage, "check: local staging has no stored values"}
	}
	names, err := exampleNames()
	if err != nil {
		return err
	}
	secrets, err := secretsNamed("public")
	if err != nil {
		return err
	}
	text, found, err := env.Values(ctx)
	if err != nil {
		return fmt.Errorf("reading the values stored for %s: %w", env.Name, err)
	}
	var faults strings.Builder
	if !found {
		faults.WriteString("no values are stored\n")
	} else {
		for _, fault := range values.Faults(values.Stored(string(text), names), names) {
			faults.WriteString(fault.Reason + "\n")
		}
	}
	slices.Sort(secrets)
	missing, err := env.MissingSecrets(ctx, secrets)
	if err != nil {
		return fmt.Errorf("reading the secrets of %s: %w", env.Name, err)
	}
	for _, name := range missing {
		faults.WriteString("the secret " + name + " is missing\n")
	}
	if faults.Len() == 0 {
		return nil
	}
	if err := c.print(ctx, faults.String()); err != nil {
		return err
	}
	return &ended{code: exitFaults}
}

// valuesCommand stores and shows the values of a public environment, by the
// rules of package values. Local staging has none.
func valuesCommand(ctx context.Context, c *call) error {
	action := c.args[1]
	if action != "show" && action != "set" {
		return &ended{exitUsage, "usage: deployer values <environment> show | set < <file>"}
	}
	env := c.environment()
	if env.Name == environment.Local {
		return errors.New("local staging has no values: its settings are in deploy/stack.local.yaml")
	}
	if action == "show" {
		stored, found, err := env.Values(ctx)
		if err != nil {
			return fmt.Errorf("reading the values stored for %s: %w", env.Name, err)
		}
		if !found {
			return fmt.Errorf("no values are stored for %s: store them with the deployer's values %s set", env.Name, env.Name)
		}
		return c.print(ctx, string(stored))
	}

	text, err := c.readAll(ctx)
	if err != nil {
		return fmt.Errorf("reading standard input: %w", err)
	}
	names, err := exampleNames()
	if err != nil {
		return err
	}
	if faults := values.FileFaults(string(text), names); len(faults) > 0 {
		return fmt.Errorf("nothing is stored for %s:\n  %s", env.Name, strings.Join(faults, "\n  "))
	}
	return withLock(ctx, c, "values set", func(env *environment.Environment) error {
		if err := env.StoreValues(ctx, text); err != nil {
			return err
		}
		c.log("stored for %s", env.Name)
		return nil
	})
}

// resume lifts the hold on an environment. Every deploy records on the backend
// service whether a person started it or not. A deploy by a person holds the
// environment at that version, and resume sets the record to automatic, until
// the next deploy by a person. The poller holds an environment too, when a
// version lacks a stored value or a secret: that hold is removed, and taken
// off the admin page. Failing at the page is logged alone. The poller then
// checks again.
func resume(ctx context.Context, c *call) error {
	err := withLock(ctx, c, "resume", func(env *environment.Environment) error {
		services, err := env.Services(ctx)
		if err != nil {
			return err
		}
		if _, deployed := services["backend"]; !deployed {
			return fmt.Errorf("there is no stack %s: no %s", env.Stack(), env.Backend())
		}
		if err := env.Resume(ctx); err != nil {
			return err
		}
		c.log("%s is no longer held", env.Name)
		return nil
	})
	if err != nil {
		return err
	}
	// The lock is not needed for the page, and Postgres may take a while.
	if err := c.environment().ClearHold(ctx); err != nil {
		c.log("the admin page may still show a hold: %v", err)
	}
	return nil
}

// unlock removes a lock left by a deploy killed outright, whoever took it.
func unlock(ctx context.Context, c *call) error {
	env := c.environment()
	record, found, err := env.ClearLock(ctx)
	if err != nil {
		return err
	}
	if !found {
		return c.print(ctx, fmt.Sprintf("lock: %s holds no lock\n", env.Name))
	}
	return c.print(ctx, fmt.Sprintf("lock: removed the lock of %s: %s\n", env.Name, record))
}

// poll deploys each new version the environment accepts, as package poller
// describes, until it is stopped. With --once it looks once, and ends with 0
// whatever it found.
//
// ACCEPTS, candidates or releases, says which versions the environment takes,
// and POLL_INTERVAL, 60 when unset, is the seconds between two looks: the stack
// sets both from the stored values. CHECK_TIMEOUT is the seconds a version's
// check is given, 30 when unset.
func poll(ctx context.Context, c *call) error {
	env := c.environment()
	if env.Name == environment.Local {
		return &ended{exitUsage, "poll: local staging has no registry to look at"}
	}
	accepts := version.Accepts(c.getenv("ACCEPTS"))
	if !accepts.Valid() {
		return &ended{exitUsage, fmt.Sprintf("poll: ACCEPTS is candidates or releases, not '%s'", accepts)}
	}
	interval, err := c.number("POLL_INTERVAL", 60)
	if err != nil {
		return err
	}
	checkLimit, err := c.number("CHECK_TIMEOUT", 30)
	if err != nil {
		return err
	}
	page, err := c.page()
	if err != nil {
		return err
	}
	prefix, backend, err := publishedImages()
	if err != nil {
		return err
	}
	return poller.New(env, poller.Settings{
		Name:        env.Name,
		Accepts:     accepts,
		Interval:    time.Duration(interval) * time.Second,
		CheckLimit:  time.Duration(checkLimit) * time.Second,
		RecordLimit: recordLimit,
		Deployer:    func(version string) string { return prefix + "nommie-deployer:" + version },
		Tags: func(ctx context.Context) ([]string, error) {
			return registry.Tags(ctx, backend, page, c.credentials())
		},
		Log: c.stderr,
	}).Run(ctx, len(c.flags) > 0)
}

const monitoringParams = "<environment> up | down | logs <service>|<LogQL> [logcli flags]"

// monitoringCommand runs the environment's monitoring, as package monitoring
// describes. It takes no lock, so it can run while a deploy does.
func monitoringCommand(ctx context.Context, c *call) error {
	env := c.environment()
	m := monitoring.New(c.docker, env.Name, env.Stack(), os.DirFS("."), c.stdout, c.stderr)
	action, rest := c.args[1], c.args[2:]
	switch {
	case action == "up" && len(rest) == 0:
		return m.Up(ctx)
	case action == "down" && len(rest) == 0:
		return m.Down(ctx)
	case action == "logs" && len(rest) > 0 && rest[0] != "" && !strings.HasPrefix(rest[0], "-"):
		return m.Logs(ctx, rest[0], rest[1:])
	}
	return &ended{exitUsage, "usage: deployer monitoring " + monitoringParams}
}
