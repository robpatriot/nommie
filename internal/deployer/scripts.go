package deployer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/stack"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// scriptCommands are the commands that scripts alone ask, so that each rule
// is written once.
func scriptCommands() []command {
	return []command{
		{name: "version check", params: "<name>", min: 1, max: 1, run: versionCheck},
		{name: "version highest", params: "candidates|releases [--all]", min: 1, max: 1, flags: []string{"--all"}, run: versionHighest},
		{name: "lock take", params: "<environment> <what>", min: 2, max: 2, ofEnvironment: true, uncut: true, run: lockTake},
		{name: "lock release", params: "<environment> <id>", min: 2, max: 2, ofEnvironment: true, uncut: true, run: lockRelease},
		{name: "ask-registry", params: "<registry>/<name>:<tag>", min: 1, max: 1, run: askRegistry},
		{name: "upstream", params: "<name> < Dockerfile.upstream", min: 1, max: 1, run: upstream},
	}
}

func versionCheck(_ context.Context, c *call) error {
	if _, ok := version.Parse(c.args[0]); !ok {
		return fmt.Errorf("%s is not a version: one is vYYYY.M.N or vYYYY.M.N-rc.N, such as v2027.3.1", c.args[0])
	}
	return nil
}

// versionHighest prints the highest version among the names on standard
// input, or with --all every one, the highest first. Names that are not
// versions are passed over, and with none it prints nothing.
func versionHighest(ctx context.Context, c *call) error {
	accepts := version.Accepts(c.args[0])
	all := len(c.flags) > 0
	if !accepts.Valid() {
		return &ended{exitUsage, "usage: deployer version highest candidates|releases [--all]"}
	}
	names, err := c.readLines(ctx)
	if err != nil {
		return err
	}
	var out strings.Builder
	for _, v := range version.Descending(names, accepts) {
		out.WriteString(v.String() + "\n")
		if !all {
			break
		}
	}
	return c.print(ctx, out.String())
}

// lockTake takes the lock and prints its id alone.
func lockTake(ctx context.Context, c *call) error {
	env, what := c.environment(), c.args[1]
	if what == "" {
		return &ended{exitUsage, "usage: deployer lock take <environment> <what>"}
	}
	id, err := env.TakeLock(ctx, what)
	if err != nil {
		return lockError(err)
	}
	if err := c.print(ctx, id+"\n"); err != nil {
		// Nobody knows the id, so nobody else would release it.
		return errors.Join(err, env.ReleaseLock(ctx, id))
	}
	return nil
}

// lockRelease removes the lock if it is still the one with the id. The
// deploy that asks is over either way, so a failure is only said.
func lockRelease(ctx context.Context, c *call) error {
	if c.args[1] == "" {
		return &ended{exitUsage, "usage: deployer lock release <environment> <id>"}
	}
	if err := c.environment().ReleaseLock(ctx, c.args[1]); err != nil {
		c.log("%v", err)
	}
	return nil
}

// askRegistry asks a registry whether it holds an image, and prints its answer:
// "present <digest>", absent, denied or unknown (registry.State).
func askRegistry(ctx context.Context, c *call) error {
	image, tag, ok := registry.ParseReference(c.args[0])
	if !ok {
		return &ended{exitUsage, "usage: deployer ask-registry <registry>/<name>:<tag>"}
	}
	return c.print(ctx, registry.Ask(ctx, image, tag, c.credentials()).String()+"\n")
}

// upstream prints the image, with its tag and digest, that the list on standard
// input, deploy/Dockerfile.upstream, gives a name.
func upstream(ctx context.Context, c *call) error {
	name := c.args[0]
	if name == "" {
		return &ended{exitUsage, "usage: deployer upstream <name> < Dockerfile.upstream"}
	}
	list, err := c.readAll(ctx)
	if err != nil {
		return fmt.Errorf("reading standard input: %w", err)
	}
	image, found := stack.Upstream(string(list), name)
	if !found {
		return fmt.Errorf("the list on standard input names no image %s", name)
	}
	return c.print(ctx, image+"\n")
}
