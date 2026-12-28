//go:build staging && monitoring

package stagingcheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// promProxy is the path of Grafana's data source proxy to Prometheus.
const promProxy = "/api/datasources/proxy/uid/prometheus"

// monitoringDashboard is the path of the dashboard that ships as a file.
const monitoringDashboard = "/api/dashboards/uid/monitoring"

// onPort sends a request meant for local staging's Grafana to the Grafana of
// an environment that has another port.
func onPort(port string) func(*http.Request) {
	return func(r *http.Request) {
		r.URL.Host = "localhost:" + port
		r.Host = r.URL.Host
	}
}

// promSeries is one series of a query's answer: Value for an instant vector,
// Values for a range.
type promSeries struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
	Values [][]any           `json:"values"`
}

// promQuery asks Prometheus through Grafana, at the time at, or now when at is
// empty.
func promQuery(t *testing.T, expr, at string, mods ...func(*http.Request)) ([]promSeries, error) {
	t.Helper()
	params := url.Values{"query": {expr}}
	if at != "" {
		params.Set("time", at)
	}
	status, body := grafanaDo(t, newClient(nil), http.MethodGet,
		promProxy+"/api/v1/query?"+params.Encode(), "", mods...)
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
func pollProm(t *testing.T, deadline time.Time, expr string, done func([]promSeries) bool, mods ...func(*http.Request)) ([]promSeries, bool) {
	t.Helper()
	for {
		series, err := promQuery(t, expr, "", mods...)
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

// requireFourJobsUp waits until `up` is 1 for each of monitoring's four jobs
// and there is no other.
func requireFourJobsUp(t *testing.T, deadline time.Time, mods ...func(*http.Request)) {
	t.Helper()
	want := []string{"alloy=1", "grafana=1", "loki=1", "prometheus=1"}
	var got []string
	_, ok := pollProm(t, deadline, "up", func(series []promSeries) bool {
		got = nil
		for _, s := range series {
			value := ""
			if len(s.Value) == 2 {
				value, _ = s.Value[1].(string)
			}
			got = append(got, s.Metric["job"]+"="+value)
		}
		slices.Sort(got)
		return slices.Equal(got, want)
	}, mods...)
	if !ok {
		t.Errorf("the query up returns %v, want %v", got, want)
	}
}

// requireMonitoringDashboard waits for the dashboard that ships as a file, and
// returns it.
func requireMonitoringDashboard(t *testing.T, mods ...func(*http.Request)) map[string]any {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		status, body := grafanaDo(t, newClient(nil), http.MethodGet, monitoringDashboard, "", mods...)
		var reply struct {
			Dashboard map[string]any `json:"dashboard"`
		}
		if status == http.StatusOK && json.Unmarshal([]byte(body), &reply) == nil && reply.Dashboard != nil {
			if reply.Dashboard["uid"] != "monitoring" || reply.Dashboard["title"] != "Monitoring" {
				t.Errorf("the dashboard has uid %v and title %v, want monitoring and Monitoring",
					reply.Dashboard["uid"], reply.Dashboard["title"])
			}
			return reply.Dashboard
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s answered %d, want the dashboard:\n%s", monitoringDashboard, status, body)
		}
		time.Sleep(time.Second)
	}
}

func TestMonitoringPrometheusCollectsItsFourContainers(t *testing.T) {
	monUp(t)
	requireFourJobsUp(t, time.Now().Add(90*time.Second))
}

// sampleTimes are the times, in seconds, of the samples of a range answer.
func sampleTimes(t *testing.T, series []promSeries) []float64 {
	t.Helper()
	var times []float64
	for _, s := range series {
		for _, v := range s.Values {
			n, ok := v[0].(json.Number)
			if !ok {
				t.Fatalf("a sample's time is %v, want a number", v[0])
			}
			at, err := n.Float64()
			if err != nil {
				t.Fatal(err)
			}
			times = append(times, at)
		}
	}
	return times
}

func TestMonitoringAlloysSeriesKeepTheirLabelsWhenItIsReplaced(t *testing.T) {
	monUp(t)
	t.Cleanup(func() { monUp(t) })
	const info = `alloy_build_info[10m]`
	if _, ok := pollProm(t, time.Now().Add(90*time.Second), info, anySeries); !ok {
		t.Fatal("Prometheus holds no alloy_build_info")
	}

	before := monContainer(t, monAlloy)
	mustDocker(t, "rm", "--force", before)
	replaced := float64(time.Now().UnixMilli()) / 1000
	monUp(t)
	if after := monContainer(t, monAlloy); after == before {
		t.Fatal("Alloy's container was not replaced")
	}
	if _, ok := pollProm(t, time.Now().Add(90*time.Second), info, func(s []promSeries) bool {
		return slices.ContainsFunc(sampleTimes(t, s), func(at float64) bool { return at > replaced })
	}); !ok {
		t.Fatal("no alloy_build_info from the new container within 90s")
	}

	// Each window holds the samples of both containers.
	for _, expr := range []string{info, `loki_write_sent_entries_total[10m]`, `up{job="alloy"}[10m]`} {
		series, ok := pollProm(t, time.Now().Add(90*time.Second), expr, anySeries)
		if !ok {
			t.Errorf("%s returns no series", expr)
		}
		for _, s := range series {
			if s.Metric["job"] != "alloy" || s.Metric["instance"] != "alloy" {
				t.Errorf("a series of %s has the labels %v, want job and instance alloy", expr, s.Metric)
			}
		}
	}
}

func TestMonitoringLogsArriveWithPrometheusStopped(t *testing.T) {
	monUp(t)
	t.Cleanup(func() { monUp(t) })
	mustDocker(t, "stop", monContainer(t, monPrometheus))
	if running := composeContainers(t, monProject, monPrometheus, false); len(running) != 0 {
		t.Fatalf("Prometheus still runs after docker stop: %v", running)
	}
	id := mustMarkedCall(t)
	if _, ok := pollEntries(t, 30*time.Second, `{service="backend"} |= "`+id+`"`, "15m", atLeast(1)); !ok {
		t.Error("with Prometheus stopped, a new line did not reach Loki within 30s")
	}
}

func TestMonitoringPrometheusCannotReachAlloy(t *testing.T) {
	monUp(t)
	prometheus := monContainer(t, monPrometheus)
	// The control: from there a name resolves and a port that is open answers.
	if out, err := wgetFrom(t, prometheus, "http://loki:3100/ready"); err != nil {
		t.Fatalf("Loki does not answer from Prometheus's namespace: %v\n%s", err, out)
	}
	out, err := wgetFrom(t, prometheus, "http://alloy:12345/-/ready")
	if err == nil || !strings.Contains(out+err.Error(), "refused") {
		t.Errorf("a connection to alloy:12345 was not refused: %v\n%s", err, out)
	}
}

func TestMonitoringPrometheusFlags(t *testing.T) {
	monUp(t)
	out, err := wgetFrom(t, monContainer(t, monPrometheus), "http://127.0.0.1:9090/api/v1/status/flags")
	if err != nil {
		t.Fatalf("asking for Prometheus's flags: %v\n%s", err, out)
	}
	var reply struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		t.Fatalf("decoding the flags: %v\n%s", err, out)
	}
	for flag, want := range map[string]string{
		"web.enable-admin-api":        "false",
		"web.enable-lifecycle":        "false",
		"storage.tsdb.retention.time": "180d",
		"storage.tsdb.retention.size": "10GiB",
	} {
		if got := reply.Data[flag]; got != want {
			t.Errorf("the flag %s is %q, want %q", flag, got, want)
		}
	}
}

// remoteWrite is the body of a remote write of one sample of the series
// nommie_test_written{marker=marker}, taken now: a WriteRequest, compressed as
// a snappy block of one literal.
func remoteWrite(marker string) string {
	message := func(b []byte, field protowire.Number, content []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(b, field, protowire.BytesType), content)
	}
	label := func(name, value string) []byte {
		return message(message(nil, 1, []byte(name)), 2, []byte(value))
	}
	sample := protowire.AppendFixed64(protowire.AppendTag(nil, 1, protowire.Fixed64Type), math.Float64bits(1))
	sample = protowire.AppendVarint(protowire.AppendTag(sample, 2, protowire.VarintType),
		uint64(time.Now().UnixMilli())) //nolint:gosec // the time is after 1970
	series := message(nil, 1, label("__name__", "nommie_test_written"))
	series = message(series, 1, label("marker", marker))
	series = message(series, 2, sample)
	request := message(nil, 1, series)

	block := binary.AppendUvarint(nil, uint64(len(request)))
	// A literal whose length, less one, is in the two bytes after the tag.
	block = append(block, 61<<2)
	block = binary.LittleEndian.AppendUint16(block, uint16(len(request)-1)) //nolint:gosec // far below 65536
	return string(append(block, request...))
}

var remoteWriteHeaders = map[string]string{
	"Content-Type":                      "application/x-protobuf",
	"Content-Encoding":                  "snappy",
	"X-Prometheus-Remote-Write-Version": "0.1.0",
}

// writeFromInside sends a remote write from within Prometheus's network
// namespace and returns the answer's status and headers. The input stays open
// until they are read, or nc could leave before them, and is then closed:
// docker run waits for its end.
func writeFromInside(t *testing.T, body string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--interactive", "--quiet",
		"--network", "container:"+monContainer(t, monPrometheus),
		"--entrypoint", "nc", listedImage(t, "grafana"), "127.0.0.1", "9090")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	head := "POST /api/v1/write HTTP/1.1\r\nHost: 127.0.0.1:9090\r\nConnection: close\r\n"
	for name, value := range remoteWriteHeaders {
		head += name + ": " + value + "\r\n"
	}
	head += "Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n"
	if _, err := io.WriteString(in, head+body); err != nil {
		t.Fatal(err)
	}
	var answer strings.Builder
	for lines := bufio.NewReader(out); ; {
		line, err := lines.ReadString('\n')
		answer.WriteString(line)
		if err != nil || line == "\r\n" {
			break
		}
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("writing to Prometheus from inside: %v\n%s%s", err, answer.String(), stderr.String())
	}
	return answer.String()
}

func TestMonitoringGrafanaRefusesToWriteThroughPrometheus(t *testing.T) {
	monUp(t)
	visitor := newClient(nil)
	prometheus := monContainer(t, monPrometheus)
	// The control: the proxy reaches Prometheus and answers a query.
	if _, err := promQuery(t, "vector(1)", ""); err != nil {
		t.Fatal(err)
	}
	// The control: the body is one Prometheus stores when it gets it.
	written := newMarker(t)
	if answer := writeFromInside(t, remoteWrite(written)); !strings.HasPrefix(answer, "HTTP/1.1 204") {
		t.Fatalf("a write from inside was answered:\n%s", answer)
	}
	if _, ok := pollProm(t, time.Now().Add(10*time.Second), `nommie_test_written{marker="`+written+`"}`, anySeries); !ok {
		t.Fatal("the sample written from inside is not returned")
	}

	id := 0
	for _, s := range dataSources(t) {
		if s.UID == "prometheus" {
			id = s.ID
		}
	}
	if id == 0 {
		t.Fatal("Grafana has no data source with the uid prometheus and a number")
	}
	byNumber := "/api/datasources/proxy/" + strconv.Itoa(id)

	refused := newMarker(t)
	asRemoteWrite := func(r *http.Request) {
		for name, value := range remoteWriteHeaders {
			r.Header.Set(name, value)
		}
	}
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/write", remoteWrite(refused)},
		{http.MethodPost, "/api/v1/admin/tsdb/delete_series?" + url.Values{"match[]": {`{marker="none"}`}}.Encode(), ""},
		{http.MethodPut, "/api/v1/admin/tsdb/snapshot", ""},
		{http.MethodPost, "/-/quit", ""},
		{http.MethodPost, "/-/reload", ""},
	} {
		var mods []func(*http.Request)
		if w.path == "/api/v1/write" {
			mods = append(mods, asRemoteWrite)
		}
		if status, reply := grafanaDo(t, visitor, w.method, promProxy+w.path, w.body, mods...); status != http.StatusForbidden {
			t.Errorf("%s %s through the proxy answered %d, want 403:\n%s", w.method, w.path, status, reply)
		}
		// By number Grafana may refuse in any way.
		if status, reply := grafanaDo(t, visitor, w.method, byNumber+w.path, w.body, mods...); status < 300 {
			t.Errorf("%s %s%s answered %d, want a refusal:\n%s", w.method, byNumber, w.path, status, reply)
		}
	}

	series, err := promQuery(t, `nommie_test_written{marker="`+refused+`"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 0 {
		t.Errorf("a write through Grafana was stored: %v", series)
	}
	if got := monContainer(t, monPrometheus); got != prometheus {
		t.Errorf("Prometheus's container is %s, was %s", got, prometheus)
	}
}

func TestMonitoringGrafanasShippedDashboardCannotBeChanged(t *testing.T) {
	monUp(t)
	visitor := newClient(nil)
	before := requireMonitoringDashboard(t)

	changed := map[string]any{}
	for k, v := range before {
		changed[k] = v
	}
	changed["description"] = "test-" + newMarker(t)
	changed["panels"] = []any{}
	save, err := json.Marshal(map[string]any{"dashboard": changed, "overwrite": true})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/dashboards/db", string(save)},
		{http.MethodDelete, monitoringDashboard, ""},
		{http.MethodDelete, "/apis/dashboard.grafana.app/v1beta1/namespaces/default/dashboards/monitoring", ""},
	} {
		if status, body := grafanaDo(t, visitor, a.method, a.path, a.body); status < 300 {
			t.Errorf("%s %s answered %d, want a refusal:\n%s", a.method, a.path, status, body)
		}
	}

	if after := requireMonitoringDashboard(t); !reflect.DeepEqual(before, after) {
		t.Errorf("the dashboard changed:\nbefore %v\nafter  %v", before, after)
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
