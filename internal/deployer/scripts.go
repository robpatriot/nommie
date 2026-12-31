package deployer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/values"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// scriptCommands are the commands that scripts alone ask, so that each rule
// is written once.
func scriptCommands() []command {
	return []command{
		{name: "version check", params: "<name>", min: 1, max: 1, run: versionCheck},
		{name: "version highest", params: "candidates|releases [--all]", min: 1, max: 2, run: versionHighest},
		{name: "lock take", params: "<environment> <what>", min: 2, max: 2, ofEnvironment: true, uncut: true, run: lockTake},
		{name: "lock release", params: "<environment> <id>", min: 2, max: 2, ofEnvironment: true, uncut: true, run: lockRelease},
		{name: "stored-values", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: storedValues},
		{name: "dns-label", params: "<host> <zone>", min: 2, max: 2, run: dnsLabel},
		{name: "image-record", params: "<image> <tag>", min: 2, max: 2, run: imageRecord},
		{name: "schema-record", params: "<environment>", min: 1, max: 1, ofEnvironment: true, run: schemaRecord},
		{name: "serves", params: "<environment> <running> <target> <stored>", min: 4, max: 4, ofEnvironment: true, run: serves},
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
	all := len(c.args) == 2
	if !accepts.Valid() || all && c.args[1] != "--all" {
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

func lines(texts []string) string {
	var out strings.Builder
	for _, text := range texts {
		out.WriteString(text + "\n")
	}
	return out.String()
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

// storedValues prints NAME=value for each variable of the example, or, when
// the values are not complete, each fault in the text that may quote one.
func storedValues(ctx context.Context, c *call) error {
	env := c.environment()
	names, err := exampleNames()
	if err != nil {
		return err
	}
	text, found, err := env.Values(ctx)
	if err != nil {
		return fmt.Errorf("reading the values stored for %s: %w", env.Name, err)
	}
	if !found {
		return fmt.Errorf("no values are stored for %s: store them with the deployer's values %s set", env.Name, env.Name)
	}
	stored := values.Stored(string(text), names)
	if faults := values.Faults(stored, names); len(faults) > 0 {
		var quoting []string
		for _, fault := range faults {
			quoting = append(quoting, fault.Quoting)
		}
		if err := c.print(ctx, lines(quoting)); err != nil {
			return err
		}
		return &ended{code: exitFaults}
	}
	var out []string
	for _, name := range names {
		out = append(out, name+"="+stored[name])
	}
	return c.print(ctx, lines(out))
}

func dnsLabel(ctx context.Context, c *call) error {
	label, ok := values.DNSLabel(c.args[0], c.args[1])
	if !ok {
		return &ended{code: exitFailed}
	}
	return c.print(ctx, label+"\n")
}

// imageRecord prints nothing for an image that is not on the host too: the
// deploy refuses either.
func imageRecord(ctx context.Context, c *call) error {
	labels, _ := c.docker.ImageLabels(ctx, c.args[0])
	record, ok := environment.BuildRecord(labels, c.args[1])
	if !ok {
		return nil
	}
	return c.print(ctx, record.String()+"\n")
}

// schemaRecord gives the reason of a failure alone on its line, for the
// message of the script that asks.
func schemaRecord(ctx context.Context, c *call) error {
	record, found, err := c.environment().SchemaRecord(ctx, recordLimit)
	if errors.As(err, &signalled{}) {
		return err
	}
	if err != nil {
		return &ended{exitFailed, strings.Join(strings.Fields(err.Error()), " ")}
	}
	if !found {
		return nil
	}
	return c.print(ctx, record.String()+"\n")
}

// serves prints "allowed" and then a line for each warning, or the one line
// of a refusal.
func serves(ctx context.Context, c *call) error {
	usage := &ended{exitUsage, "usage: deployer serves <environment> <running> <target> <stored>"}
	var running *schema.Backend
	if c.args[1] != "" {
		backend, ok := schema.ParseBackend(c.args[1])
		if !ok {
			return usage
		}
		running = &backend
	}
	target, ok := schema.ParseRecord(c.args[2])
	if !ok {
		return usage
	}
	var stored *schema.Record
	if c.args[3] != "" {
		record, ok := schema.ParseRecord(c.args[3])
		if !ok {
			return usage
		}
		stored = &record
	}
	verdict := schema.Serves(c.args[0], running, target, stored)
	if !verdict.Allowed {
		if err := c.print(ctx, verdict.Refusal+"\n"); err != nil {
			return err
		}
		return &ended{code: exitFailed}
	}
	return c.print(ctx, lines(slices.Concat([]string{"allowed"}, verdict.Warnings)))
}
