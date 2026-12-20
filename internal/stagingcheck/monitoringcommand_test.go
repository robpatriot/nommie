//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func stackListed(t *testing.T, stack string) bool {
	t.Helper()
	return slices.Contains(strings.Fields(mustDocker(t, "stack", "ls", "--format", "{{.Name}}")), stack)
}

func networkExists(name string) bool {
	_, err := docker(30*time.Second, "network", "inspect", name)
	return err == nil
}

func volumeExists(name string) bool {
	_, err := docker(30*time.Second, "volume", "inspect", name)
	return err == nil
}

func TestMonitoringUpDeploysTheStack(t *testing.T) {
	monDown(t)
	monUp(t)
	if !stackListed(t, monStack) {
		t.Errorf("the stack %s is not deployed", monStack)
	}
	for _, service := range []string{monLoki, monAlloy, monGrafana} {
		if got := replicas(t, service); got != "1/1" {
			t.Errorf("%s replicas = %s, want 1/1", service, got)
		}
		running := strings.Fields(mustDocker(t, "service", "ps", "-q", "--no-trunc", "--filter", "desired-state=running", service))
		if len(running) != 1 {
			t.Errorf("%s has %d tasks wanted running, want 1", service, len(running))
		}
		state := mustDocker(t, "service", "ps", "--filter", "desired-state=running", "--format", "{{.CurrentState}}", service)
		if !strings.HasPrefix(strings.TrimSpace(state), "Running") {
			t.Errorf("the task of %s is %q, want Running", service, strings.TrimSpace(state))
		}
	}
	// Up returns only once Loki answers: a query is answered at once.
	if _, err := logcli(t, "labels", "--since=1m"); err != nil {
		t.Errorf("Loki does not answer right after up: %v", err)
	}
	status, body := grafanaGet(t, newClient(nil), "/api/health")
	if status != http.StatusOK {
		t.Fatalf("GET /api/health answered %d, want 200:\n%s", status, body)
	}
	var health struct {
		Database string `json:"database"`
	}
	if err := json.Unmarshal([]byte(body), &health); err != nil {
		t.Fatalf("decoding /api/health: %v\n%s", err, body)
	}
	if health.Database != "ok" {
		t.Errorf("Grafana's database is %q, want ok:\n%s", health.Database, body)
	}
}

func TestMonitoringUpTwiceReplacesNothing(t *testing.T) {
	monUp(t)
	services := []string{monLoki, monAlloy, monGrafana}
	before := make([][]string, len(services))
	for i, service := range services {
		before[i] = monitoringTasks(t, service)
	}
	monUp(t)
	for i, service := range services {
		if after := monitoringTasks(t, service); !slices.Equal(before[i], after) {
			t.Errorf("a second up changed the tasks of %s:\nbefore %v\nafter  %v", service, before[i], after)
		}
	}
}

// Criterion 7.
func TestMonitoringUsageErrorsExit2AndChangeNothing(t *testing.T) {
	monUp(t)
	before := monitoringSnapshot(t)
	cases := map[string][]string{
		"no arguments":          {},
		"an environment alone":  {"local"},
		"an unknown command":    {"local", "restart"},
		"an empty command":      {"local", ""},
		"up with an argument":   {"local", "up", "extra"},
		"down with an argument": {"local", "down", "extra"},
		"logs with no query":    {"local", "logs"},
		"upper case":            {"Local", "up"},
		"upper case down":       {"Local", "down"},
		"a digit first":         {"1local", "down"},
		"a hyphen first":        {"-local", "down"},
		"an underscore":         {"loc_al", "down"},
		"a dot":                 {"local.x", "down"},
		"empty name":            {"", "down"},
		"a space":               {"local x", "down"},
	}
	for name, args := range cases {
		r := runMonitoring(t, time.Minute, args...)
		if r.code != 2 {
			t.Errorf("%s: exit %d, want 2\n%s", name, r.code, r.all())
		}
	}
	if after := monitoringSnapshot(t); after != before {
		t.Errorf("a usage error changed the host:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}
