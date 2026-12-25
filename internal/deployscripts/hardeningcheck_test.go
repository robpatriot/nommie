package deployscripts_test

import (
	"regexp"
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
	services := []struct{ name, file string }{
		{"postgres", "postgres.yaml"},
		{"backend", "stack.yaml"},
		{"caddy", "stack.yaml"},
		{"poller", "stack.yaml"},
		{"migrate", "migrate.yaml"},
		{"publish", "publish.yaml"},
	}
	settings := []struct {
		key   string
		named *regexp.Regexp
	}{
		{"read_only", regexp.MustCompile(`read_only`)},
		{"cap_drop", regexp.MustCompile(`cap_drop`)},
		{"memory", regexp.MustCompile(`memory`)},
		{"pids", regexp.MustCompile(`pids|process`)},
	}
	for _, svc := range services {
		for _, setting := range settings {
			t.Run(svc.name+" without "+setting.key, func(t *testing.T) {
				t.Parallel()
				out, err := runCheckEnvironmentsOnCopy(t, svc.file, func(body string) string {
					return hcRemove(body, svc.name, setting.key)
				})
				if err == nil {
					t.Fatalf("check-environments passed with %s lacking %s\n%s", svc.name, setting.key, out)
				}
				wantExitOne(t, out, err)
				named := false
				for _, line := range strings.Split(out, "\n") {
					_, lacked, ok := strings.Cut(line, svc.name+" is not hardened: it lacks ")
					named = named || ok && setting.named.MatchString(lacked)
					if strings.Contains(line, " is not hardened") && !ok {
						t.Errorf("check-environments names another service than %s: %q", svc.name, line)
					}
				}
				if !named {
					t.Errorf("check-environments said\n%s\nwant %q and the setting %s", out,
						svc.name+" is not hardened: it lacks", setting.key)
				}
			})
		}
	}
}
