//go:build staging && monitoring

package stagingcheck

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// replaceInSection replaces old, which must occur once between the first
// start and the end that follows it, so that no planted change is a no-op or
// lands elsewhere. An empty end is the end of the file.
func replaceInSection(t *testing.T, file, start, end, old, replacement string) string {
	t.Helper()
	from := strings.Index(file, start)
	if from < 0 {
		t.Fatalf("no %q in the file", start)
	}
	to := len(file)
	if end != "" {
		n := strings.Index(file[from+len(start):], end)
		if n < 0 {
			t.Fatalf("no %q after %q in the file", end, start)
		}
		to = from + len(start) + n
	}
	section := file[from:to]
	if got := strings.Count(section, old); got != 1 {
		t.Fatalf("%q occurs %d times after %q, want once", old, got, start)
	}
	return file[:from] + strings.Replace(section, old, replacement, 1) + file[to:]
}

// faultNamed says whether a line of the script's own names the thing at fault:
// the service, or with kind "network" the network.
func faultNamed(out, kind, name string) bool {
	word := regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(name) + `(\s|$)`)
	if kind == "network" {
		word = regexp.MustCompile(`\bnetwork ` + regexp.QuoteMeta(name) + `(\s|$)`)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "check-environments:") && word.MatchString(line) {
			return true
		}
	}
	return false
}

// check-environments fails when monitoring.yaml does not render, when,
// rendered for production, it holds the word staging, and when it loses one
// of the things that keep its services and networks secure. Shown on a copy
// of the script and of deploy/ with one change; the unchanged copy passes.
func TestMonitoringCheckEnvironmentsChecksTheStackFile(t *testing.T) {
	root := repoRoot(t)
	script, err := os.ReadFile(filepath.Join(root, "scripts", "check-environments"))
	if err != nil {
		t.Fatal(err)
	}
	stack := monitoringFile(t, "monitoring.yaml")
	local := monitoringFile(t, "monitoring.local.yaml")
	runWith := func(t *testing.T, monitoringStack, localStack string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		copyDir(t, filepath.Join(root, "deploy"), filepath.Join(dir, "deploy"))
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "check-environments"), script, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "deploy", "monitoring.yaml"), []byte(monitoringStack), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "deploy", "monitoring.local.yaml"), []byte(localStack), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "scripts", "check-environments"))
		cmd.Dir = dir
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	run := func(t *testing.T, monitoringStack string) (string, error) {
		t.Helper()
		return runWith(t, monitoringStack, local)
	}
	requireExit1 := func(t *testing.T, out string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("check-environments passed\n%s", out)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("exit %v, want 1\n%s", err, out)
		}
		if !strings.Contains(out, "monitoring.yaml") {
			t.Errorf("the failure does not name monitoring.yaml:\n%s", out)
		}
	}

	t.Run("unchanged copy passes", func(t *testing.T) {
		if out, err := run(t, stack); err != nil {
			t.Fatalf("check-environments: %v\n%s", err, out)
		}
	})
	t.Run("a file that does not render", func(t *testing.T) {
		out, err := run(t, "services: {\n")
		requireExit1(t, out, err)
	})
	t.Run("the word staging in the rendered file", func(t *testing.T) {
		needle := "      STACK: ${STACK:?}\n"
		if !strings.Contains(stack, needle) {
			t.Fatalf("monitoring.yaml has no line %q to add to", needle)
		}
		out, err := run(t, strings.Replace(stack, needle, needle+"      NOTE: staging\n", 1))
		requireExit1(t, out, err)
	})

	requireFault := func(t *testing.T, out string, err error, kind, name string) {
		t.Helper()
		requireExit1(t, out, err)
		if !faultNamed(out, kind, name) {
			t.Errorf("the failure does not name the %s %s:\n%s", kind, name, out)
		}
	}

	// A service's part of the file runs to the next one's.
	services := []struct{ name, start, end, memory, pids string }{
		{"loki", "\n  loki:\n", "\n  alloy:\n", "512M", "200"},
		{"alloy", "\n  alloy:\n", "\n  grafana:\n", "256M", "200"},
		{"grafana", "\n  grafana:\n", "\nnetworks:\n", "512M", "500"},
	}
	for _, s := range services {
		for what, line := range map[string]string{
			"read_only":              "    read_only: true\n",
			"cap_drop":               "    cap_drop: [ALL]\n",
			"its memory limit":       "          memory: " + s.memory + "\n",
			"its limit on processes": "          pids: " + s.pids + "\n",
		} {
			t.Run(s.name+" lacks "+what, func(t *testing.T) {
				out, err := run(t, replaceInSection(t, stack, s.start, s.end, line, ""))
				requireFault(t, out, err, "service", s.name)
			})
		}
	}

	defaultLines := "    name: ${STACK:?}-monitoring_default\n    internal: true\n"
	lokiLines := "  loki:\n    internal: true\n"
	for _, c := range []struct{ name, network, old, replacement string }{
		{"default is not internal", "default", defaultLines, "    name: ${STACK:?}-monitoring_default\n"},
		{"loki is not internal", "loki", lokiLines, "  loki: {}\n"},
		{"default is attachable", "default", defaultLines, defaultLines + "    attachable: true\n"},
		{"loki is attachable", "loki", lokiLines, lokiLines + "    attachable: true\n"},
	} {
		t.Run("the network "+c.name, func(t *testing.T) {
			out, err := run(t, replaceInSection(t, stack, "\nnetworks:\n", "\nconfigs:\n", c.old, c.replacement))
			requireFault(t, out, err, "network", c.network)
		})
	}

	for _, c := range []struct {
		name, service, old, replacement string
		at                              int
	}{
		{"loki off the network loki", "loki", "    networks: [default, loki]\n", "    networks: [default]\n", 0},
		{"alloy also on loki", "alloy", "    networks: [default]\n", "    networks: [default, loki]\n", 1},
		{"grafana also on default", "grafana", "      loki:\n", "      loki:\n      default:\n", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := services[c.at]
			out, err := run(t, replaceInSection(t, stack, s.start, s.end, c.old, c.replacement))
			requireFault(t, out, err, "service", c.service)
		})
	}

	// The stack is checked with local staging's differences too.
	t.Run("the local differences open a network", func(t *testing.T) {
		if strings.Contains(local, "\nnetworks:") {
			t.Fatal("monitoring.local.yaml has networks already, so none can be added")
		}
		out, err := runWith(t, stack, local+"\nnetworks:\n  loki:\n    attachable: true\n")
		requireFault(t, out, err, "network", "loki")
	})
}
