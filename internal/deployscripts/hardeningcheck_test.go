package deployscripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// hcRemove removes the line that sets key from the service's block of a stack
// file, leaving the body as it is when the block holds no such line.
func hcRemove(body, service, key string) string {
	start := strings.Index(body, "\n  "+service+":\n")
	if start < 0 {
		return body
	}
	start += len("\n  " + service + ":\n")
	end := len(body)
	// The block ends at the next service or top-level key.
	if next := regexp.MustCompile(`(?m)^( {2})?[A-Za-z]`).FindStringIndex(body[start:]); next != nil {
		end = start + next[0]
	}
	line := regexp.MustCompile(`(?m)^ +` + key + `:.*\n`).FindStringIndex(body[start:end])
	if line == nil {
		return body
	}
	return body[:start+line[0]] + body[start+line[1]:]
}

// scripts/check-environments fails when a long-running service or a job lacks
// a read-only root filesystem, cap_drop: [ALL], a memory limit or a process
// limit, naming the service and the setting.
func TestCheckEnvironmentsRequiresHardening(t *testing.T) {
	everyService := map[string][]string{ // by the file that defines them
		"postgres.yaml": {"postgres"},
		"stack.yaml":    {"backend", "caddy", "poller"},
		"migrate.yaml":  {"migrate"},
		"publish.yaml":  {"publish"},
	}
	// Every service, in each stack that has it.
	everywhere := []string{
		"local main backend", "local main caddy", "local main poller", "local main postgres", "local migration migrate",
		"public main backend", "public main caddy", "public main poller", "public main postgres", "public migration migrate",
		"publish publish",
	}
	lacks := regexp.MustCompile(`(?m)^check-environments: the (.+) stack's (\S+) is not hardened: it lacks (.*)$`)
	// The script reports every fault it finds, so one run shows a setting
	// missing from every service. The last shows that a service is not named
	// for what another of its file lacks.
	cases := []struct {
		name, key string
		named     *regexp.Regexp
		services  map[string][]string
		want      []string // "<stack> <service>", sorted
	}{
		{"without read_only", "read_only", regexp.MustCompile(`read_only`), everyService, everywhere},
		{"without cap_drop", "cap_drop", regexp.MustCompile(`cap_drop`), everyService, everywhere},
		{"without memory", "memory", regexp.MustCompile(`memory`), everyService, everywhere},
		{"without pids", "pids", regexp.MustCompile(`pids|process`), everyService, everywhere},
		{"the backend alone without cap_drop", "cap_drop", regexp.MustCompile(`cap_drop`),
			map[string][]string{"stack.yaml": {"backend"}}, []string{"local main backend", "public main backend"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			changes := map[string]func(string) string{}
			for file, names := range c.services {
				changes[file] = func(body string) string {
					for _, name := range names {
						body = hcRemove(body, name, c.key)
					}
					return body
				}
			}
			out, err := runCheckEnvironmentsWithChanges(t, changes)
			wantExitOne(t, out, err)
			var got []string
			for _, m := range lacks.FindAllStringSubmatch(out, -1) {
				got = append(got, m[1]+" "+m[2])
				if !c.named.MatchString(m[3]) {
					t.Errorf("%q names another setting than %s", m[0], c.key)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("check-environments said\n%s\nit names %q as not hardened; want %q", out, got, c.want)
			}
		})
	}
}
