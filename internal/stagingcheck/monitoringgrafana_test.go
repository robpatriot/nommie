//go:build staging && monitoring

package stagingcheck

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// grafanaDo sends a request to Grafana with the client and returns the status
// and the body. A body is sent as JSON.
func grafanaDo(t *testing.T, client *http.Client, method, path, body string, mods ...func(*http.Request)) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, grafanaURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, mod := range mods {
		mod(req)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: reading the body: %v", method, path, err)
	}
	return resp.StatusCode, string(b)
}

// mustGrafanaSignIn signs in to Grafana as the email, failing the test when
// the sign-in itself breaks; whether Grafana lets the email in is for the
// test to check.
func mustGrafanaSignIn(t *testing.T, email string) *http.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client, err := grafanaSignIn(ctx, email)
	if err != nil {
		t.Fatalf("signing in to Grafana: %v", err)
	}
	return client
}

// requireAllowedSession fails unless the client is signed in as the allowed
// email.
func requireAllowedSession(t *testing.T, client *http.Client) {
	t.Helper()
	status, body := grafanaGet(t, client, "/api/user")
	if status != http.StatusOK {
		t.Fatalf("GET /api/user answered %d, want 200:\n%s", status, body)
	}
	var user struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal([]byte(body), &user); err != nil {
		t.Fatalf("decoding /api/user: %v\n%s", err, body)
	}
	if user.Email != grafanaEmail {
		t.Errorf("GET /api/user email = %q, want %q", user.Email, grafanaEmail)
	}
}

// refusedEmail is an email the role rule does not allow, new for each call.
func refusedEmail(t *testing.T) string {
	t.Helper()
	return "refused-" + newMarker(t)[:10] + "@example.test"
}

// Criterion 9, with the services' replicas in TestMonitoringUpDeploysTheStack.
func TestMonitoringGrafanaAnswersHealthy(t *testing.T) {
	monUp(t)
	for _, service := range []string{monLoki, monAlloy, monGrafana} {
		if got := replicas(t, service); got != "1/1" {
			t.Errorf("%s replicas = %s, want 1/1", service, got)
		}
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
		t.Errorf("health database = %q, want ok:\n%s", health.Database, body)
	}
}

// Criterion 10.
func TestMonitoringUpTwiceReplacesNoGrafanaTask(t *testing.T) {
	monUp(t)
	before := monitoringTasks(t, monGrafana)
	monUp(t)
	if after := monitoringTasks(t, monGrafana); !slices.Equal(before, after) {
		t.Errorf("a second up changed the tasks of grafana:\nbefore %v\nafter  %v", before, after)
	}
}

// Criterion 11.
func TestMonitoringUpThroughTheDeployer(t *testing.T) {
	monDown(t)
	out, err := runDeployer(t, 5*time.Minute, nil, "monitoring", "local", "up")
	if err != nil {
		t.Fatalf("the deployer's monitoring local up: %v\n%s", err, out)
	}
	if got := replicas(t, monGrafana); got != "1/1" {
		t.Errorf("%s replicas = %s after up through the deployer, want 1/1", monGrafana, got)
	}
}

// Criterion 12.
func TestMonitoringGrafanaSignsInTheAllowedEmail(t *testing.T) {
	monUp(t)
	client := mustGrafanaSignIn(t, grafanaEmail)
	requireAllowedSession(t, client)
	status, body := grafanaGet(t, client, "/api/user/orgs")
	if status != http.StatusOK {
		t.Fatalf("GET /api/user/orgs answered %d, want 200:\n%s", status, body)
	}
	var orgs []struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal([]byte(body), &orgs); err != nil {
		t.Fatalf("decoding /api/user/orgs: %v\n%s", err, body)
	}
	if !slices.ContainsFunc(orgs, func(o struct {
		Role string `json:"role"`
	}) bool {
		return o.Role == "Admin"
	}) {
		t.Errorf("the allowed email has no organisation with role Admin:\n%s", body)
	}
}

// Criterion 13.
func TestMonitoringGrafanaRefusesAnyOtherEmail(t *testing.T) {
	monUp(t)
	admin := mustGrafanaSignIn(t, grafanaEmail)
	requireAllowedSession(t, admin)
	other := refusedEmail(t)
	refused := mustGrafanaSignIn(t, other)
	if status, body := grafanaGet(t, refused, "/api/user"); status != http.StatusUnauthorized {
		t.Errorf("GET /api/user after signing in as %s answered %d, want 401:\n%s", other, status, body)
	}
	status, body := grafanaGet(t, admin, "/api/org/users")
	if status != http.StatusOK {
		t.Fatalf("GET /api/org/users answered %d, want 200:\n%s", status, body)
	}
	if strings.Contains(strings.ToLower(body), other) {
		t.Errorf("the organisation's users hold the refused email %s:\n%s", other, body)
	}
}

// Criterion 14.
func TestMonitoringGrafanaHasNoOtherWayIn(t *testing.T) {
	monUp(t)
	anonymous := newClient(nil)
	for _, path := range []string{"/api/user", "/api/search"} {
		if status, body := grafanaGet(t, anonymous, path); status != http.StatusUnauthorized {
			t.Errorf("GET %s with no session answered %d, want 401:\n%s", path, status, body)
		}
	}
	status, body := grafanaDo(t, anonymous, http.MethodGet, "/api/org", "", func(r *http.Request) {
		r.SetBasicAuth("admin", "admin")
	})
	if status != http.StatusUnauthorized {
		t.Errorf("GET /api/org with basic auth admin:admin answered %d, want 401:\n%s", status, body)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := newClient(jar)
	status, body = grafanaDo(t, client, http.MethodPost, "/login", `{"user":"admin","password":"admin"}`)
	if status == http.StatusOK {
		t.Errorf("POST /login with admin/admin answered 200:\n%s", body)
	}
	if status, body := grafanaGet(t, client, "/api/user"); status != http.StatusUnauthorized {
		t.Errorf("GET /api/user after POST /login answered %d, want 401:\n%s", status, body)
	}
}

// Criterion 15.
func TestMonitoringGrafanaHasOneProvisionedDataSource(t *testing.T) {
	monUp(t)
	client := mustGrafanaSignIn(t, grafanaEmail)
	status, body := grafanaGet(t, client, "/api/datasources/uid/loki")
	if status != http.StatusOK {
		t.Fatalf("GET /api/datasources/uid/loki answered %d, want 200:\n%s", status, body)
	}
	var source struct {
		Type      string `json:"type"`
		URL       string `json:"url"`
		IsDefault bool   `json:"isDefault"`
		ReadOnly  bool   `json:"readOnly"`
	}
	if err := json.Unmarshal([]byte(body), &source); err != nil {
		t.Fatalf("decoding the data source: %v\n%s", err, body)
	}
	if source.Type != "loki" || source.URL != "http://loki:3100" || !source.IsDefault || !source.ReadOnly {
		t.Errorf("the data source is %+v, want type loki, URL http://loki:3100, isDefault and readOnly", source)
	}

	status, body = grafanaDo(t, client, http.MethodDelete, "/api/datasources/uid/loki", "")
	if status >= 200 && status < 300 {
		t.Errorf("DELETE /api/datasources/uid/loki answered %d, want a refusal:\n%s", status, body)
	}
	if status, body := grafanaGet(t, client, "/api/datasources/uid/loki"); status != http.StatusOK {
		t.Errorf("the data source is gone after the refused DELETE: GET answered %d:\n%s", status, body)
	}
}

// Criterion 16.
func TestMonitoringGrafanaReadsTheSitesLogsThroughLoki(t *testing.T) {
	monUp(t)
	client := mustGrafanaSignIn(t, grafanaEmail)
	id := mustMarkedCall(t)

	var last string
	found := false
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Second) {
		now := time.Now()
		params := url.Values{
			"query": {`{stack="nommie-local",service="backend"} |= "` + id + `"`},
			"start": {strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10)},
			"end":   {strconv.FormatInt(now.Add(time.Minute).UnixNano(), 10)},
			"limit": {"100"},
		}
		status, body := grafanaGet(t, client, "/api/datasources/proxy/uid/loki/loki/api/v1/query_range?"+params.Encode())
		last = body
		if status == http.StatusOK {
			var reply struct {
				Data struct {
					Result []struct {
						Values [][]string `json:"values"`
					} `json:"result"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(body), &reply); err == nil {
				for _, stream := range reply.Data.Result {
					for _, v := range stream.Values {
						if len(v) == 2 && strings.Contains(v[1], id) {
							found = true
						}
					}
				}
			}
		} else {
			last = strconv.Itoa(status) + " " + body
		}
		if found || time.Now().After(deadline) {
			break
		}
	}
	if !found {
		t.Errorf("the line of the call with trace id %s was not found through Grafana within 60s; last answer:\n%s", id, last)
	}
}

// Criterion 17.
func TestMonitoringGrafanaDashboardSurvivesDownAndUp(t *testing.T) {
	monUp(t)
	uid := "t" + newMarker(t)[:12]
	title := "kept " + uid
	client := mustGrafanaSignIn(t, grafanaEmail)
	save := `{"dashboard":{"uid":"` + uid + `","title":"` + title + `","panels":[],"schemaVersion":39},"overwrite":true}`
	if status, body := grafanaDo(t, client, http.MethodPost, "/api/dashboards/db", save); status != http.StatusOK {
		t.Fatalf("POST /api/dashboards/db answered %d, want 200:\n%s", status, body)
	}

	monDown(t)
	monUp(t)

	client = mustGrafanaSignIn(t, grafanaEmail)
	status, body := grafanaGet(t, client, "/api/dashboards/uid/"+uid)
	if status != http.StatusOK {
		t.Fatalf("GET /api/dashboards/uid/%s after down and up answered %d, want 200:\n%s", uid, status, body)
	}
	var reply struct {
		Dashboard struct {
			Title string `json:"title"`
		} `json:"dashboard"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatalf("decoding the dashboard: %v\n%s", err, body)
	}
	if reply.Dashboard.Title != title {
		t.Errorf("the dashboard's title is %q after down and up, want %q", reply.Dashboard.Title, title)
	}
}

// Criterion 18.
func TestMonitoringGrafanaIsHardened(t *testing.T) {
	monUp(t)
	c := inspectService(t, monGrafana)
	if runsAsRoot(c.Config.User) {
		t.Errorf("Grafana runs as user %q, want one that is not root", c.Config.User)
	}
	if !c.HostConfig.ReadonlyRootfs {
		t.Error("Grafana's root filesystem is not read-only")
	}
	if !slices.Contains(c.HostConfig.CapDrop, "ALL") {
		t.Errorf("Grafana's dropped capabilities are %v, want ALL", c.HostConfig.CapDrop)
	}
	for _, m := range c.Mounts {
		if m.Type == "bind" {
			t.Errorf("Grafana has a bind mount at %s", m.Destination)
		}
	}
	if c.HostConfig.Memory <= 0 {
		t.Error("Grafana's container has no memory limit")
	}
	log := c.HostConfig.LogConfig
	if log.Type != "json-file" || log.Config["max-size"] != "10m" || log.Config["max-file"] != "3" {
		t.Errorf("Grafana's log is %s %v, want json-file with max-size 10m and max-file 3", log.Type, log.Config)
	}
	ports := strings.TrimSpace(mustDocker(t, "service", "inspect", "--format", "{{json .Endpoint.Ports}}", monGrafana))
	if ports != "null" && ports != "[]" {
		t.Errorf("service %s publishes ports: %s", monGrafana, ports)
	}
	if len(c.HostConfig.PortBindings) != 0 {
		t.Errorf("Grafana has port bindings: %v", c.HostConfig.PortBindings)
	}
}

// networksOfService lists, for each container of the service, the names of
// its networks, sorted.
func networksOfService(t *testing.T, service string) [][]string {
	t.Helper()
	ids := strings.Fields(mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "label=com.docker.swarm.service.name="+service))
	if len(ids) == 0 {
		t.Fatalf("no running container of %s", service)
	}
	var all [][]string
	for _, id := range ids {
		var inspected []monInspect
		if err := json.Unmarshal([]byte(mustDocker(t, "inspect", id)), &inspected); err != nil || len(inspected) != 1 {
			t.Fatalf("decoding docker inspect of %s: %v", id, err)
		}
		var names []string
		for name := range inspected[0].NetworkSettings.Networks {
			names = append(names, name)
		}
		slices.Sort(names)
		all = append(all, names)
	}
	return all
}

// Criterion 19.
func TestMonitoringContainersJoinExactlyTheirNetworks(t *testing.T) {
	monUp(t)
	const site = "nommie-local"
	want := map[string][]string{
		monGrafana:         {monLoki, monGrafanaNetwork},
		monLoki:            {monNetwork, monLoki},
		monAlloy:           {monNetwork},
		site + "_caddy":    {site + "_default", monGrafanaNetwork},
		site + "_fakeidp":  {site + "_default", monGrafanaNetwork},
		site + "_postgres": {site + "_default"},
		backendService:     {site + "_default"},
	}
	for service, networks := range want {
		networks = slices.Clone(networks)
		slices.Sort(networks)
		for _, got := range networksOfService(t, service) {
			if !slices.Equal(got, networks) {
				t.Errorf("a container of %s is on %v, want exactly %v", service, got, networks)
			}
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

// Criterion 21.
func TestMonitoringGrafanaNameDoesNotReachTheBackends(t *testing.T) {
	monUp(t)
	status, body := grafanaGet(t, newClient(nil), "/api/version")
	if status == http.StatusOK {
		t.Errorf("GET %s/api/version answered 200: the backends are reached under Grafana's name:\n%s", grafanaURL, body)
	}
}

// Criterion 25.
func TestMonitoringGrafanaLinesReachLoki(t *testing.T) {
	monUp(t)
	if _, ok := pollEntries(t, 60*time.Second, `{stack="nommie-local-monitoring",service="grafana"}`, "30m", atLeast(1)); !ok {
		t.Error("no line of Grafana in Loki within 60s of up")
	}
}

// Criterion 26.
func TestMonitoringGrafanaLogsHoldNoEmail(t *testing.T) {
	monUp(t)
	other := refusedEmail(t)
	start := time.Now()
	requireAllowedSession(t, mustGrafanaSignIn(t, grafanaEmail))
	mustGrafanaSignIn(t, other)

	// Each sign-in writes a line for its request; wait until one written
	// after start is in Loki, so that the search is not over older lines
	// alone.
	signedIn := func(entries []monEntry) bool {
		for _, e := range entries {
			at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
			if err == nil && !at.Before(start.Truncate(time.Second)) {
				return true
			}
		}
		return false
	}
	if _, ok := pollEntries(t, 60*time.Second, `{service="grafana"} |= "path=/login/generic_oauth"`, "30m", signedIn); !ok {
		t.Fatal("no line of a sign-in in Loki within 60s")
	}
	entries, err := queryEntries(t, `{service="grafana"}`, "30m")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		line := strings.ToLower(e.Line)
		for _, email := range []string{grafanaEmail, other} {
			if strings.Contains(line, email) {
				t.Errorf("a line of Grafana holds the email %s: %s", email, e.Line)
			}
		}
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

// removeWithin runs a docker removal, again and again within the limit, until
// it succeeds or says the thing is not there: containers take a few seconds
// to stop after their stack is removed, and hold what they use until then.
func removeWithin(limit time.Duration, args ...string) error {
	deadline := time.Now().Add(limit)
	for {
		out, err := docker(30*time.Second, args...)
		if err == nil || strings.Contains(out, "No such") || strings.Contains(out, "not found") {
			return nil
		}
		if time.Now().After(deadline) {
			return &removeError{args: args, out: out}
		}
		time.Sleep(2 * time.Second)
	}
}

type removeError struct {
	args []string
	out  string
}

func (e *removeError) Error() string {
	return "docker " + strings.Join(e.args, " ") + " did not succeed in time:\n" + e.out
}
