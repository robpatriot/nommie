//go:build staging && monitoring

package stagingcheck

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Criterion 3.
func TestMonitoringDownKeepsTheVolumes(t *testing.T) {
	monUp(t)
	monDown(t)
	if stackListed(t, monStack) {
		t.Errorf("the stack %s is still deployed after down", monStack)
	}
	if networkExists(monNetwork) {
		t.Errorf("the network %s is still there after down", monNetwork)
	}
	if !networkExists(monGrafanaNetwork) {
		t.Errorf("down removed the network %s", monGrafanaNetwork)
	}
	if _, err := docker(30*time.Second, "secret", "inspect", monStack+"_grafana_client_secret"); err != nil {
		t.Errorf("down removed the secret %s_grafana_client_secret: %v", monStack, err)
	}
	for _, volume := range []string{monStack + "_loki-data", monStack + "_alloy-data", monStack + "_grafana-data"} {
		if !volumeExists(volume) {
			t.Errorf("down removed the volume %s", volume)
		}
	}
	// With no stack there, down still exits 0.
	if r := runMonitoring(t, 3*time.Minute, "local", "down"); r.code != 0 {
		t.Errorf("down with no stack exited %d:\n%s", r.code, r.all())
	}
	for _, volume := range []string{monStack + "_loki-data", monStack + "_alloy-data", monStack + "_grafana-data"} {
		if !volumeExists(volume) {
			t.Errorf("the second down removed the volume %s", volume)
		}
	}
}

// Criterion 6.
func TestMonitoringLogsWhenNotRunning(t *testing.T) {
	monDown(t)
	for _, arg := range []string{"backend", `{service="caddy"}`} {
		r := runMonitoring(t, time.Minute, "local", "logs", arg)
		if r.code == 0 {
			t.Errorf("logs %s exited 0 with monitoring stopped", arg)
		}
		if !strings.Contains(strings.ToLower(r.all()), "not running") {
			t.Errorf("logs %s does not say that monitoring is not running:\n%s", arg, r.all())
		}
	}
}

// Criterion 20.
func TestMonitoringDownLeavesTheSiteAndGrafanaAnswers502(t *testing.T) {
	monDown(t)
	client := newClient(nil)
	for _, target := range []string{siteURL + "/", siteURL + "/api/version"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s with monitoring down answered %d, want 200", target, resp.StatusCode)
		}
	}
	status := 0
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
		status, _ = grafanaGet(t, client, "/")
		if status == http.StatusBadGateway || time.Now().After(deadline) {
			break
		}
	}
	if status != http.StatusBadGateway {
		t.Errorf("GET %s/ with monitoring down answered %d, want 502", grafanaURL, status)
	}
}

// Criterion 29.
func TestMonitoringUpMakesTheMissingSecret(t *testing.T) {
	monDown(t)
	secret := monStack + "_grafana_client_secret"
	if err := removeWithin(time.Minute, "secret", "rm", secret); err != nil {
		t.Fatal(err)
	}
	monUp(t)
	if _, err := docker(30*time.Second, "secret", "inspect", secret); err != nil {
		t.Fatalf("the secret %s does not exist after up: %v", secret, err)
	}
	client := mustGrafanaSignIn(t, grafanaEmail)
	requireAllowedSession(t, client)
	status, body := grafanaGet(t, client, "/api/user/orgs")
	if status != http.StatusOK || !strings.Contains(body, `"Admin"`) {
		t.Errorf("GET /api/user/orgs answered %d without the role Admin:\n%s", status, body)
	}
}
