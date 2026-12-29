//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Grafana lets in whoever reaches it, so a page of another site must not
// reach it by a name of its own that resolves to this host.
func TestMonitoringGrafanaRedirectsAnyOtherHost(t *testing.T) {
	monUp(t)
	client := newClient(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	const labels = "/api/datasources/proxy/uid/loki/loki/api/v1/labels"
	// The control: under its own name it answers.
	if status, body := grafanaDo(t, http.MethodGet, labels, ""); status != http.StatusOK {
		t.Fatalf("GET %s answered %d, want 200:\n%s", labels, status, body)
	}
	for _, host := range []string{"rebound.example.test:3000", "127.0.0.1:3000"} {
		for _, path := range []string{"/", labels} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, grafanaURL+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = host
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("GET %s with Host %s: %v", path, host, err)
			}
			_ = resp.Body.Close()
			to, err := url.Parse(resp.Header.Get("Location"))
			if resp.StatusCode < 300 || resp.StatusCode > 399 || err != nil || to.Host != "localhost:3000" {
				t.Errorf("GET %s with Host %s answered %d, to %v; want a redirect to localhost:3000", path, host, resp.StatusCode, to)
			}
		}
	}
}

// dataSourceNumbers are the numbers of Grafana's data sources by uid, without
// those built into Grafana, whose type is "datasource".
func dataSourceNumbers(t *testing.T) map[string]int {
	t.Helper()
	status, body := grafanaDo(t, http.MethodGet, "/api/frontend/settings", "")
	var settings struct {
		Datasources map[string]struct {
			ID   int    `json:"id"`
			UID  string `json:"uid"`
			Type string `json:"type"`
		} `json:"datasources"`
	}
	if err := json.Unmarshal([]byte(body), &settings); status != http.StatusOK || err != nil {
		t.Fatalf("GET /api/frontend/settings answered %d, %v:\n%s", status, err, body)
	}
	numbers := map[string]int{}
	for _, s := range settings.Datasources {
		if s.Type != "datasource" {
			numbers[s.UID] = s.ID
		}
	}
	return numbers
}

// Loki and Prometheus have no sign-in, so what a visitor may ask of them is
// what Grafana lets through: reading, and nothing that writes or deletes.
func TestMonitoringGrafanaRefusesToChangeWhatIsStored(t *testing.T) {
	monUp(t)
	numbers := dataSourceNumbers(t)
	if len(numbers) != 2 || numbers["loki"] == 0 || numbers["prometheus"] == 0 {
		t.Fatalf("Grafana's data sources are %v, want loki and prometheus alone", numbers)
	}
	// The controls: the proxy reaches both.
	for _, path := range []string{"loki/loki/api/v1/labels", "prometheus/api/v1/labels"} {
		if status, body := grafanaDo(t, http.MethodGet, "/api/datasources/proxy/uid/"+path, ""); status != http.StatusOK {
			t.Fatalf("GET %s through the proxy answered %d:\n%s", path, status, body)
		}
	}

	// A selector that matches nothing real.
	none := url.QueryEscape(`{service="test-no-such-service"}`)
	for _, w := range []struct{ source, method, path string }{
		{"loki", http.MethodPost, "/loki/api/v1/push"},
		{"loki", http.MethodPost, "/loki/api/v1/delete?start=1&query=" + none},
		{"prometheus", http.MethodPost, "/api/v1/write"},
		{"prometheus", http.MethodPost, "/api/v1/admin/tsdb/delete_series?match[]=" + none},
	} {
		// Grafana also has a path to its proxy by a data source's number, where
		// it may refuse in any way.
		for proxy, refused := range map[string]func(int) bool{
			"/api/datasources/proxy/uid/" + w.source: func(status int) bool { return status == http.StatusForbidden },
			"/api/datasources/proxy/" + strconv.Itoa(numbers[w.source]): func(status int) bool {
				return status >= 300
			},
		} {
			if status, body := grafanaDo(t, w.method, proxy+w.path, "{}"); !refused(status) {
				t.Errorf("%s %s%s answered %d, want a refusal by Grafana:\n%s", w.method, proxy, w.path, status, body)
			}
		}
	}

	// Nor may a visitor point Grafana at another address.
	const source = `{"name":"test","type":"loki","access":"proxy","url":"http://elsewhere:3100"}`
	for _, w := range []struct{ method, path string }{
		{http.MethodPost, "/api/datasources"},
		{http.MethodPut, "/api/datasources/uid/loki"},
		{http.MethodDelete, "/api/datasources/uid/loki"},
	} {
		if status, body := grafanaDo(t, w.method, w.path, source); status != http.StatusForbidden {
			t.Errorf("%s %s answered %d, want 403:\n%s", w.method, w.path, status, strings.TrimSpace(body))
		}
	}
}
