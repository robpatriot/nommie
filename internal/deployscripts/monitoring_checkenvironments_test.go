package deployscripts_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These tests run scripts/check-environments on a copy of deploy/ whose
// monitoring.yaml is changed.

// monitoringServices are the services of monitoring's project.
var monitoringServices = []string{"loki", "alloy", "prometheus", "grafana"}

// faultsHolding are the check's own lines that hold every one of words.
func faultsHolding(out string, words ...string) []string {
	var found []string
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "check-environments: ") {
			continue
		}
		rest := strings.TrimPrefix(line, "check-environments: ")
		if !slices.ContainsFunc(words, func(w string) bool {
			return !regexp.MustCompile(`(^|[^a-z_])` + regexp.QuoteMeta(w) + `($|[^a-z_])`).MatchString(rest)
		}) {
			found = append(found, line)
		}
	}
	return found
}

func TestCheckEnvironmentsPassesMonitoringAsItIs(t *testing.T) {
	t.Parallel()
	readFiles(t, repoRoot(t), "scripts/check-environments", "deploy/monitoring.yaml")
	if out, err := runCheckEnvironmentsWithChanges(t, nil); err != nil {
		t.Fatalf("check-environments: %v\n%s", err, out)
	}
}

// Criterion 23: it fails when monitoring.yaml does not render.
func TestCheckEnvironmentsRequiresThatMonitoringRenders(t *testing.T) {
	t.Parallel()
	out := checkWithEdit(t, networkEdit{"monitoring.yaml", "${LOKI_IMAGE:?}", "${NOT_A_VARIABLE:?}"})
	if len(faultsHolding(out, "monitoring.yaml")) == 0 {
		t.Errorf("check-environments said\n%s\nwant it to name monitoring.yaml", out)
	}
}

// Criterion 23: it fails, naming the service, when a service lacks
// cap_drop: [ALL] or a limit on memory or on processes.
func TestCheckEnvironmentsRequiresMonitoringsConfinement(t *testing.T) {
	cases := []struct {
		name   string
		change func(body, service string) string
		// what the fault says is lacking
		lacking string
	}{
		{"no cap_drop", func(b, s string) string { return hcRemove(b, s, "cap_drop") }, "cap_drop"},
		{"cap_drop of less than all", func(b, s string) string {
			start := strings.Index(b, "\n  "+s+":\n")
			return b[:start] + strings.Replace(b[start:], "cap_drop: [ALL]", "cap_drop: [NET_RAW]", 1)
		}, "cap_drop"},
		{"no memory limit", func(b, s string) string { return hcRemove(b, s, "memory") }, "memory"},
		{"no process limit", func(b, s string) string { return hcRemove(b, s, "pids") }, "pids"},
	}
	for _, c := range cases {
		for _, service := range monitoringServices {
			t.Run(service+", "+c.name, func(t *testing.T) {
				t.Parallel()
				out, err := runCheckEnvironmentsOnCopy(t, "monitoring.yaml", func(body string) string {
					return c.change(body, service)
				})
				wantExitOne(t, out, err)
				if len(faultsHolding(out, service, c.lacking)) == 0 {
					t.Errorf("check-environments said\n%s\nwant it to name %s and %s", out, service, c.lacking)
				}
				for _, other := range monitoringServices {
					if other != service && len(faultsHolding(out, other, c.lacking)) != 0 {
						t.Errorf("check-environments said\n%s\nit names %s, which lacks nothing", out, other)
					}
				}
			})
		}
	}
}

// It fails, naming the service, when a service is on other networks than its
// own: Loki and Prometheus on two, one with Alloy and one with Grafana, Alloy
// on the first alone, and Grafana on the second and one of its own.
func TestCheckEnvironmentsRequiresMonitoringsNetworks(t *testing.T) {
	const (
		loki       = "    networks: [default, loki]\n"
		alloy      = "    networks: [default]\n"
		prometheus = "    networks: [loki, default]\n"
		grafana    = "    networks: [loki, grafana]\n"
	)
	cases := []struct {
		name, service, from, to string
	}{
		{"loki off Grafana's", "loki", loki, "    networks: [default]\n"},
		{"loki off Alloy's", "loki", loki, "    networks: [loki]\n"},
		{"loki on Grafana's own too", "loki", loki, "    networks: [default, loki, grafana]\n"},
		{"alloy on Loki's with Grafana", "alloy", alloy, "    networks: [default, loki]\n"},
		{"alloy on Grafana's own", "alloy", alloy, "    networks: [default, grafana]\n"},
		{"alloy elsewhere", "alloy", alloy, "    networks: [grafana]\n"},
		{"grafana on Alloy's", "grafana", grafana, "    networks: [default, loki, grafana]\n"},
		{"grafana without its own", "grafana", grafana, "    networks: [loki]\n"},
		{"grafana off Loki's", "grafana", grafana, "    networks: [grafana]\n"},
		{"prometheus off Grafana's", "prometheus", prometheus, "    networks: [default]\n"},
		{"prometheus off Alloy's", "prometheus", prometheus, "    networks: [loki]\n"},
		{"prometheus on Grafana's own too", "prometheus", prometheus, "    networks: [loki, default, grafana]\n"},
		{"prometheus on Grafana's own alone", "prometheus", prometheus, "    networks: [grafana]\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, networkEdit{"monitoring.yaml", c.from, c.to})
			if len(faultsHolding(out, c.service, "network")) == 0 && len(faultsHolding(out, c.service, "networks")) == 0 {
				t.Errorf("check-environments said\n%s\nwant it to name %s over its networks", out, c.service)
			}
		})
	}
}

// Criterion 23: it fails, naming the network, when either of Loki's networks
// is not internal.
func TestCheckEnvironmentsRequiresLokisNetworksInternal(t *testing.T) {
	for _, network := range []string{"default", "loki"} {
		for name, to := range map[string]string{
			"says nothing": "  " + network + ": {}\n",
			"says false":   "  " + network + ":\n    internal: false\n",
		} {
			t.Run(network+" "+name, func(t *testing.T) {
				t.Parallel()
				out := checkWithEdit(t, networkEdit{"monitoring.yaml", "  " + network + ":\n    internal: true\n", to})
				if len(faultsHolding(out, network, "internal")) == 0 {
					t.Errorf("check-environments said\n%s\nwant it to say the network %s is not internal", out, network)
				}
			})
		}
	}
}

// Criterion 23: it fails, naming the service, when a published port is not
// bound to 127.0.0.1, or a service other than Grafana publishes one.
func TestCheckEnvironmentsRequiresPortsOnLoopback(t *testing.T) {
	const (
		bound      = `- "127.0.0.1:${GRAFANA_PORT:?}:3000"`
		loki       = "    networks: [default, loki]\n"
		alloy      = "    networks: [default]\n"
		prometheus = "    networks: [loki, default]\n"
	)
	cases := []struct {
		name, service, from, to string
	}{
		{"no address", "grafana", bound, `- "${GRAFANA_PORT:?}:3000"`},
		{"every address", "grafana", bound, `- "0.0.0.0:${GRAFANA_PORT:?}:3000"`},
		{"an address of a network", "grafana", bound, `- "192.0.2.1:${GRAFANA_PORT:?}:3000"`},
		{"a second port with no address", "grafana", bound, bound + "\n      - \"3100:3100\""},
		{"loki on loopback", "loki", loki, loki + "    ports: [\"127.0.0.1:3100:3100\"]\n"},
		{"alloy on loopback", "alloy", alloy, alloy + "    ports: [\"127.0.0.1:12345:12345\"]\n"},
		{"prometheus on loopback", "prometheus", prometheus, prometheus + "    ports: [\"127.0.0.1:9090:9090\"]\n"},
		{"prometheus on every address", "prometheus", prometheus, prometheus + "    ports: [\"9090:9090\"]\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, networkEdit{"monitoring.yaml", c.from, c.to})
			if len(faultsHolding(out, c.service, "port")) == 0 {
				t.Errorf("check-environments said\n%s\nwant it to name %s over a port", out, c.service)
			}
		})
	}
}

// Criterion 23: it fails when monitoring.yaml, rendered for production, holds
// the word staging.
func TestCheckEnvironmentsRefusesStagingInMonitoring(t *testing.T) {
	const environment = "      GF_SERVER_ROOT_URL: http://localhost:${GRAFANA_PORT:?}/\n"
	for name, value := range map[string]string{
		"a value":        "staging",
		"within a value": "http://Staging.example.test",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := checkWithEdit(t, networkEdit{"monitoring.yaml", environment, environment + "      NOTE: " + value + "\n"})
			if len(faultsHolding(out, "monitoring.yaml", "staging")) == 0 {
				t.Errorf("check-environments said\n%s\nwant it to say monitoring.yaml holds the word staging", out)
			}
		})
	}
}
