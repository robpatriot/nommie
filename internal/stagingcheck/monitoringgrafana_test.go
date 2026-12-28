//go:build staging && monitoring

package stagingcheck

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// lokiProxy is the path of Grafana's data source proxy to Loki.
const lokiProxy = "/api/datasources/proxy/uid/loki"

// requireMarkedLineThroughGrafana fails unless a visitor's log query through
// Grafana finds the line of the call with the trace id.
func requireMarkedLineThroughGrafana(t *testing.T, client *http.Client, id string) {
	t.Helper()
	var last string
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Second) {
		now := time.Now()
		params := url.Values{
			"query": {`{stack="nommie-local",service="backend"} |= "` + id + `"`},
			"start": {strconv.FormatInt(now.Add(-30*time.Minute).UnixNano(), 10)},
			"end":   {strconv.FormatInt(now.Add(time.Minute).UnixNano(), 10)},
			"limit": {"100"},
		}
		status, body := grafanaGet(t, client, lokiProxy+"/loki/api/v1/query_range?"+params.Encode())
		last = strconv.Itoa(status) + " " + body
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
							return
						}
					}
				}
			}
		}
		if time.Now().After(deadline) {
			t.Errorf("the line with trace id %s was not found through Grafana within 60s; last answer:\n%s", id, last)
			return
		}
	}
}

func TestMonitoringGrafanaLetsAVisitorReadLogsAndSaveDashboards(t *testing.T) {
	monUp(t)
	// No cookie jar and no credentials.
	visitor := newClient(nil)
	id := mustMarkedCall(t)
	requireMarkedLineThroughGrafana(t, visitor, id)

	status, body := grafanaGet(t, visitor, lokiProxy+"/loki/api/v1/labels")
	var labels struct {
		Status string   `json:"status"`
		Data   []string `json:"data"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(body), &labels) != nil ||
		labels.Status != "success" || len(labels.Data) == 0 {
		t.Errorf("listing Loki's labels answered %d:\n%s", status, body)
	}

	dashboard := `{"dashboard":{"title":"test-` + newMarker(t) + `","panels":[]},"overwrite":false}`
	status, body = grafanaDo(t, visitor, http.MethodPost, "/api/dashboards/db", dashboard)
	if status != http.StatusOK {
		t.Fatalf("creating a dashboard answered %d, want 200:\n%s", status, body)
	}
	var made struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal([]byte(body), &made); err != nil || made.UID == "" {
		t.Fatalf("no uid of the dashboard made: %v\n%s", err, body)
	}
	t.Cleanup(func() { grafanaDo(t, visitor, http.MethodDelete, "/api/dashboards/uid/"+made.UID, "") })
	if status, body := grafanaGet(t, visitor, "/api/dashboards/uid/"+made.UID); status != http.StatusOK {
		t.Errorf("reading the dashboard just made answered %d, want 200:\n%s", status, body)
	}

	source := `{"name":"test-` + newMarker(t) + `","type":"loki","access":"proxy","url":"http://loki:3100"}`
	if status, body := grafanaDo(t, visitor, http.MethodPost, "/api/datasources", source); status != http.StatusForbidden {
		t.Errorf("adding a data source answered %d, want 403:\n%s", status, body)
	}
}

type frontendSource struct {
	ID        int    `json:"id"`
	UID       string `json:"uid"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	IsDefault bool   `json:"isDefault"`
	ReadOnly  bool   `json:"readOnly"`
}

// dataSources are the data sources Grafana gives its pages, without those
// built into Grafana, whose type is "datasource".
func dataSources(t *testing.T) []frontendSource {
	t.Helper()
	status, body := grafanaGet(t, newClient(nil), "/api/frontend/settings")
	if status != http.StatusOK {
		t.Fatalf("GET /api/frontend/settings answered %d, want 200:\n%s", status, body)
	}
	var settings struct {
		Datasources map[string]frontendSource `json:"datasources"`
	}
	if err := json.Unmarshal([]byte(body), &settings); err != nil {
		t.Fatalf("decoding the frontend settings: %v", err)
	}
	var sources []frontendSource
	for _, s := range settings.Datasources {
		if s.Type != "datasource" {
			sources = append(sources, s)
		}
	}
	return sources
}

func TestMonitoringGrafanaHasTwoDataSourcesItsPagesCannotEdit(t *testing.T) {
	monUp(t)
	sources := dataSources(t)
	if len(sources) != 2 {
		t.Fatalf("Grafana's data sources are %+v, want Loki and Prometheus alone", sources)
	}
	slices.SortFunc(sources, func(a, b frontendSource) int { return strings.Compare(a.Name, b.Name) })
	if s := sources[0]; s.Name != "Loki" || s.Type != "loki" || !s.IsDefault || !s.ReadOnly {
		t.Errorf("the data source is %+v, want Loki, of type loki, the default and read-only", s)
	}
	if s := sources[1]; s.Name != "Prometheus" || s.UID != "prometheus" || s.Type != "prometheus" || s.IsDefault || !s.ReadOnly {
		t.Errorf("the data source is %+v, want Prometheus, with the uid prometheus, read-only and not the default", s)
	}

	visitor := newClient(nil)
	for uid, change := range map[string]string{
		"loki":       `{"name":"Loki","type":"loki","access":"proxy","url":"http://elsewhere:3100"}`,
		"prometheus": `{"name":"Prometheus","type":"prometheus","access":"proxy","url":"http://elsewhere:9090"}`,
	} {
		path := "/api/datasources/uid/" + uid
		if status, body := grafanaDo(t, visitor, http.MethodPut, path, change); status != http.StatusForbidden {
			t.Errorf("changing the data source %s answered %d, want 403:\n%s", uid, status, body)
		}
		if status, body := grafanaDo(t, visitor, http.MethodDelete, path, ""); status != http.StatusForbidden {
			t.Errorf("deleting the data source %s answered %d, want 403:\n%s", uid, status, body)
		}
	}
}

func TestMonitoringGrafanaRedirectsAnyOtherHost(t *testing.T) {
	monUp(t)
	client := newClient(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	requests := []struct{ method, path, body string }{
		{http.MethodGet, "/", ""},
		{http.MethodGet, "/explore", ""},
		{http.MethodGet, "/api/search", ""},
		{http.MethodGet, lokiProxy + "/loki/api/v1/labels", ""},
		{http.MethodPost, "/api/dashboards/db", `{"dashboard":{"title":"test-other-host","panels":[]}}`},
	}
	for _, host := range []string{"rebound.example.test:3000", "127.0.0.1:3000", "grafana.localhost:3000"} {
		for _, r := range requests {
			var location string
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			req, err := http.NewRequestWithContext(ctx, r.method, grafanaURL+r.path, strings.NewReader(r.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Host = host
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s %s with Host %s: %v", r.method, r.path, host, err)
			}
			b, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			location = resp.Header.Get("Location")
			if resp.StatusCode < 300 || resp.StatusCode > 399 {
				t.Errorf("%s %s with Host %s answered %d, want a redirect:\n%s", r.method, r.path, host, resp.StatusCode, b)
				continue
			}
			to, err := url.Parse(location)
			if err != nil || to.Scheme != "http" || to.Host != "localhost:3000" {
				t.Errorf("%s %s with Host %s is redirected to %q, want http://localhost:3000", r.method, r.path, host, location)
			}
			for _, data := range []string{`"database"`, `"data"`, `"uid"`} {
				if strings.Contains(string(b), data) {
					t.Errorf("%s %s with Host %s was given data:\n%s", r.method, r.path, host, b)
				}
			}
		}
	}

	// These answer under any name, and hold nothing of the logs.
	for _, path := range []string{"/healthz", "/api/health", "/metrics"} {
		status, body := grafanaDo(t, client, http.MethodGet, path, "", func(r *http.Request) {
			r.Host = "rebound.example.test:3000"
		})
		if status != http.StatusOK {
			t.Errorf("GET %s with another Host answered %d, want 200:\n%s", path, status, body)
		}
	}

	id := monContainer(t, monGrafana)
	if health := inspectFormat(t, id, "{{.State.Health.Status}}"); health != "healthy" {
		t.Errorf("Grafana's health check is %s, want healthy", health)
	}
}

// deletionRequests is Loki's own list of deletion requests.
func deletionRequests(t *testing.T) []json.RawMessage {
	t.Helper()
	out, err := wgetFrom(t, monContainer(t, monLoki), "http://127.0.0.1:3100/loki/api/v1/delete")
	if err != nil {
		t.Fatalf("listing Loki's deletion requests: %v\n%s", err, out)
	}
	var all []json.RawMessage
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("decoding Loki's deletion requests: %v\n%s", err, out)
	}
	return all
}

func TestMonitoringGrafanaRefusesToDeleteOrWriteThroughLoki(t *testing.T) {
	monUp(t)
	visitor := newClient(nil)
	// The control: the proxy reaches Loki.
	if status, body := grafanaGet(t, visitor, lokiProxy+"/loki/api/v1/labels"); status != http.StatusOK {
		t.Fatalf("listing Loki's labels through the proxy answered %d:\n%s", status, body)
	}

	// Selectors and labels that match no line of anything real.
	now := time.Now()
	deletion := url.Values{
		"query": {`{service="test-no-such-service"}`},
		"start": {strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)},
		"end":   {strconv.FormatInt(now.Unix(), 10)},
	}
	deletePath := "/loki/api/v1/delete?" + deletion.Encode()
	push := `{"streams":[{"stream":{"service":"test-pushed"},"values":[["` +
		strconv.FormatInt(now.UnixNano(), 10) + `","written through Grafana"]]}]}`

	if status, body := grafanaDo(t, visitor, http.MethodPost, lokiProxy+deletePath, ""); status != http.StatusForbidden {
		t.Errorf("POST delete through the proxy answered %d, want 403:\n%s", status, body)
	}
	if status, body := grafanaDo(t, visitor, http.MethodPost, lokiProxy+"/loki/api/v1/push", push); status != http.StatusForbidden {
		t.Errorf("POST push through the proxy answered %d, want 403:\n%s", status, body)
	}
	// The proxy's path by the data source's number, which Grafana may refuse
	// in any way.
	sources := dataSources(t)
	loki := slices.IndexFunc(sources, func(s frontendSource) bool { return s.UID == "loki" })
	if loki < 0 {
		t.Fatalf("Grafana has no data source with the uid loki: %+v", sources)
	}
	byID := "/api/datasources/proxy/" + strconv.Itoa(sources[loki].ID)
	for path, body := range map[string]string{deletePath: "", "/loki/api/v1/push": push} {
		if status, reply := grafanaDo(t, visitor, http.MethodPost, byID+path, body); status < 300 {
			t.Errorf("POST %s%s answered %d, want a refusal:\n%s", byID, path, status, reply)
		}
	}

	if got := deletionRequests(t); len(got) != 0 {
		t.Errorf("Loki holds deletion requests: %s", got)
	}
}

func TestMonitoringGrafanaIsNotServedByCaddy(t *testing.T) {
	monUp(t)
	// The control: Caddy answers for the site's name.
	if resp, body := getBody(t, "/", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s/ answered %d:\n%s", siteURL, resp.StatusCode, body)
	}

	const name = "grafana.localhost:8443"
	transport := newTransport()
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:8443")
	}
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, ServerName: "grafana.localhost"} //nolint:gosec // local staging's own certificate
	client := &http.Client{
		Transport:     transport,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, path := range []string{"/", "/api/health", "/login"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+name+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			// No certificate for the name, so no connection.
			continue
		}
		b, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(b) + resp.Header.Get("Location") + resp.Header.Get("Set-Cookie"))
		if strings.Contains(text, "grafana") || strings.Contains(text, `"database"`) {
			t.Errorf("GET https://%s%s answered %d with Grafana's answer:\n%s", name, path, resp.StatusCode, b)
		}
	}
}
