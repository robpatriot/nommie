// Package status says where an environment stands, for deploying it, as lines
// of `name: value`:
//
//	environment:            its name
//	running:                the tag of the backend's image, or nothing
//	version:                the version the running deploy was started as,
//	                        none when not of a version, unknown when not
//	                        recorded, - when not deployed
//	last deployed:          what the last deploy whose backends converged
//	                        deployed, as "<version> (<tag>) at <UTC time>",
//	                        kept when the site is taken down, so that it
//	                        says what the deployer's up brings back; none
//	                        when nothing was recorded
//	schema:                 the database's schema record, the newest build
//	                        migrated into it and the versions its schema
//	                        serves, in the words of schema.Record.Summary;
//	                        none without one, unknown when it cannot be read,
//	                        - when not deployed
//	held:                   yes when deployed by a person, until the
//	                        deployer's resume; "yes, <version> needs: <what
//	                        it lacks>" when the poller held it for a stored
//	                        value or a secret; no; - when not deployed
//	polling:                on, off, or not running when the poller
//	                        (deploy/scripts/poll) should run and does not
//	highest:                the highest version the stored SITE_ACCEPTS
//	                        accepts in the registry, none, unknown when it
//	                        cannot be read in time or nothing is stored, -
//	                        for local staging
//	last automatic:         the version the poller last started, and when,
//	                        or none
//	last automatic result:  running, succeeded, failed with its exit code,
//	                        not started, unknown when its container is gone
//	                        or of another version, - with none started
//	registry:               where the backend's image comes from, such as
//	                        ghcr.io/owner, none for an image built on the
//	                        host, - when not deployed
//	backends:               how many backends the service wants, - when not
//	                        deployed
//	secrets:                all present when the swarm has every secret the
//	                        stacks name, or missing and the short names of
//	                        those it lacks
//	values:                 stored, none stored, - for local staging
//	SITE_<NAME>:            one line for each stored value, in the order of
//	                        public.env.example, when values are stored: the
//	                        value, or "<in effect> -> <stored>" when the next
//	                        deploy changes it. The value in effect is read
//	                        from the setting stack.public.yaml passes it to,
//	                        unknown when that cannot be read and unset when
//	                        the service lacks the setting; with no such
//	                        service there is no arrow. SITE_BACKENDS is
//	                        compared with the number on backends:.
//	                        SITE_ALLOWED_EMAILS shows how many entries, and
//	                        the entries a change adds and removes, never the
//	                        whole list.
//
// A value that Docker, Postgres or the registry could not give is unknown.
package status

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/schema"
)

const (
	unknown = "unknown"
	none    = "none"
	// absent is the value of what an environment does not have.
	absent = "-"
)

// show is an answer's value in words, or what stands for one not found.
func show[T any](a Answer[T], ifNone string, words func(T) string) string {
	switch a.State {
	case Found:
		return words(a.Value)
	case None:
		return ifNone
	case Unknown:
	}
	return unknown
}

func same(s string) string { return s }

// Lines are the lines to print. failed says that the last automatic deploy
// did.
func (f Facts) Lines() (lines []string, failed bool) {
	line := func(name, value string) { lines = append(lines, name+": "+value) }
	local := f.Environment == environment.Local

	running, recorded, held, from := f.backend()
	schemaLine := absent
	if f.Backend.State != None {
		schemaLine = show(f.Schema, none, schema.Record.Summary)
	}
	highest, stored := absent, absent
	if !local {
		highest = show(f.Highest, none, same)
		stored = show(f.Stored, "none stored", func(map[string]string) string { return "stored" })
	}
	result, failed := f.automaticResult()

	line("environment", f.Environment)
	line("running", running)
	line("version", recorded)
	line("last deployed", show(f.LastDeployed, none, func(d environment.Deployed) string {
		return fmt.Sprintf("%s (%s) at %s", d.Version, d.Tag, d.At)
	}))
	line("schema", schemaLine)
	line("held", held)
	line("polling", f.polling())
	line("highest", highest)
	line("last automatic", show(f.LastAutomatic, none, func(d environment.Deployed) string {
		return d.Version + " at " + d.At
	}))
	line("last automatic result", result)
	line("registry", from)
	line("backends", show(f.backends(), absent, same))
	line("secrets", show(f.MissingSecrets, unknown, func(missing []string) string {
		if len(missing) == 0 {
			return "all present"
		}
		return "missing " + strings.Join(missing, ", ")
	}))
	line("values", stored)

	if local || f.Stored.State != Found {
		return lines, failed
	}
	for _, name := range f.Names {
		if value, ok := f.Stored.Value[name]; ok && strings.HasPrefix(name, "SITE_") {
			line(name, f.row(name, value))
		}
	}
	return lines, failed
}

func (f Facts) backend() (running, recorded, held, from string) {
	switch f.Backend.State {
	case Unknown:
		return unknown, unknown, unknown, unknown
	case None:
		return "nothing", absent, absent, absent
	case Found:
	}
	service := f.Backend.Value
	image, _, _ := strings.Cut(service.Image, "@")
	running = image[strings.LastIndex(image, ":")+1:]

	// A deploy from before the label was recorded has none.
	recorded = service.Labels[environment.Version]
	if recorded == "" {
		recorded = unknown
	}

	held = "yes"
	if service.Labels[environment.StartedBy] == environment.Automatic {
		held = "no"
	} else if reason := service.Labels[environment.HeldFor]; reason != "" {
		held = "yes, " + reason
	}

	from = unknown
	const name = "nommie-backend:"
	if strings.HasPrefix(image, name) {
		from = none
	} else if i := strings.LastIndex(image, "/"+name); i >= 0 {
		from = image[:i]
	}
	return running, recorded, held, from
}

func (f Facts) backends() Answer[string] {
	if f.Backend.State != Found {
		return Answer[string]{State: f.Backend.State}
	}
	if f.Backend.Value.Replicas == nil {
		return Answer[string]{}
	}
	return Is(strconv.Itoa(*f.Backend.Value.Replicas))
}

func (f Facts) polling() string {
	switch {
	case f.Poller.State == Unknown:
		return unknown
	case f.Poller.State == None || f.Poller.Value.Wanted == 0:
		return "off"
	case f.Poller.Value.Running == 0:
		return "not running"
	default:
		return "on"
	}
}

func (f Facts) automaticResult() (result string, failed bool) {
	switch f.LastAutomatic.State {
	case Unknown:
		return unknown, false
	case None:
		return absent, false
	case Found:
	}
	container := f.AutomaticContainer.Value
	if f.AutomaticContainer.State != Found || container.Labels[environment.AutomaticDeploy] != f.LastAutomatic.Value.Version {
		return unknown, false
	}
	switch container.Status {
	case "running", "restarting", "paused", "removing":
		return "running", false
	case "created":
		return "not started", false
	}
	if container.ExitCode == 0 {
		return "succeeded", false
	}
	return fmt.Sprintf("failed, exit %d", container.ExitCode), true
}

// row is what is shown of a stored value.
func (f Facts) row(name, stored string) string {
	words := same
	if name == "SITE_ALLOWED_EMAILS" {
		words = func(list string) string { return count(len(entries(list))) }
	}
	effect, unset := f.effect(name)
	switch {
	case unset:
		return "unset -> " + words(stored)
	case effect.State == None, effect.State == Found && effect.Value == stored:
		return words(stored)
	case effect.State == Unknown:
		return "unknown -> " + words(stored)
	case name == "SITE_ALLOWED_EMAILS":
		return allowlistChange(entries(effect.Value), entries(stored))
	}
	return effect.Value + " -> " + stored
}

// entries are the allowlist's entries as the backend reads them: each part
// between commas, trimmed and in lower case, once, empty parts left out. The
// backend's own auth.ParseAllowlist is not used, since that package needs
// more than the standard library.
func entries(list string) []string {
	var out []string
	for part := range strings.SplitSeq(list, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" && !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

func count(entries int) string {
	switch entries {
	case 0:
		return "empty, anyone may sign up"
	case 1:
		return "1 entry"
	default:
		return fmt.Sprintf("%d entries", entries)
	}
}

func allowlistChange(now, later []string) string {
	adds := without(later, now)
	removes := without(now, later)
	row := count(len(now)) + " -> "
	if len(later) == 0 {
		row += count(0)
	} else {
		row += strconv.Itoa(len(later))
	}
	if len(adds) > 0 {
		row += ", adds " + strings.Join(adds, ", ")
	}
	if len(removes) > 0 {
		row += ", removes " + strings.Join(removes, ", ")
	}
	if len(adds)+len(removes) == 0 {
		row += ", same entries"
	}
	return row
}

func without(list, others []string) []string {
	var out []string
	for _, entry := range list {
		if !slices.Contains(others, entry) {
			out = append(out, entry)
		}
	}
	return out
}
