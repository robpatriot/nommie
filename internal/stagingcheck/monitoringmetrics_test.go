//go:build staging && monitoring

package stagingcheck

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// promProxy is the path of Grafana's data source proxy to Prometheus.
const promProxy = "/api/datasources/proxy/uid/prometheus"

// monitoringDashboard is the path of the dashboard that ships as a file.
const monitoringDashboard = "/api/dashboards/uid/monitoring"

// promSeries is one series of a query's answer. Values are the samples of a
// range, each a time and a value.
type promSeries struct {
	Values [][]any `json:"values"`
}

// promQuery asks Prometheus through Grafana, at the time at, or now when at is
// empty.
func promQuery(t *testing.T, expr, at string) ([]promSeries, error) {
	t.Helper()
	params := url.Values{"query": {expr}}
	if at != "" {
		params.Set("time", at)
	}
	status, body := grafanaDo(t, http.MethodGet,
		promProxy+"/api/v1/query?"+params.Encode(), "")
	var reply struct {
		Status string `json:"status"`
		Data   struct {
			Result []promSeries `json:"result"`
		} `json:"data"`
	}
	d := json.NewDecoder(strings.NewReader(body))
	d.UseNumber()
	if err := d.Decode(&reply); status != http.StatusOK || err != nil || reply.Status != "success" {
		return nil, fmt.Errorf("query %s answered %d: %s", expr, status, body)
	}
	return reply.Data.Result, nil
}

// pollProm repeats a query until done accepts its series or the deadline
// passes. It asks at least once.
func pollProm(t *testing.T, deadline time.Time, expr string, done func([]promSeries) bool) ([]promSeries, bool) {
	t.Helper()
	for {
		series, err := promQuery(t, expr, "")
		if err == nil && done(series) {
			return series, true
		}
		if time.Now().After(deadline) {
			if err != nil {
				t.Log(err)
			}
			return series, false
		}
		time.Sleep(2 * time.Second)
	}
}

func anySeries(s []promSeries) bool { return len(s) > 0 }

// requireMonitoringDashboard waits for the dashboard that ships as a file, and
// returns it.
func requireMonitoringDashboard(t *testing.T) map[string]any {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		status, body := grafanaDo(t, http.MethodGet, monitoringDashboard, "")
		var reply struct {
			Dashboard map[string]any `json:"dashboard"`
		}
		if status == http.StatusOK && json.Unmarshal([]byte(body), &reply) == nil && reply.Dashboard != nil {
			return reply.Dashboard
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s answered %d, want the dashboard:\n%s", monitoringDashboard, status, body)
		}
		time.Sleep(time.Second)
	}
}

// expressions are the queries held anywhere within a part of a dashboard.
func expressions(part any) []string {
	var all []string
	switch p := part.(type) {
	case map[string]any:
		for key, value := range p {
			if expr, ok := value.(string); ok && key == "expr" {
				all = append(all, expr)
			}
			all = append(all, expressions(value)...)
		}
	case []any:
		for _, value := range p {
			all = append(all, expressions(value)...)
		}
	}
	return all
}

func TestMonitoringEveryQueryOfTheDashboardReturnsSeries(t *testing.T) {
	monUp(t)
	deadline := time.Now().Add(3 * time.Minute)
	queries := expressions(requireMonitoringDashboard(t)["panels"])
	if len(queries) == 0 {
		t.Fatal("the dashboard holds no query")
	}
	for _, query := range queries {
		expr := strings.ReplaceAll(query, "$__rate_interval", "2m")
		if _, ok := pollProm(t, deadline, expr, anySeries); !ok {
			t.Errorf("the query %s returns no series", expr)
		}
	}
}
