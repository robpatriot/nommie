// Package monitoring starts, stops and reads the monitoring of one
// environment: Loki, Alloy, Prometheus and Grafana, a Docker Compose project of
// their own (deploy/monitoring.yaml). It is optional, and no deploy starts,
// waits for or checks it: a check keeps this package and those of a deploy from
// importing each other.
//
// It reads no stored value and no secret, so it works the same for local
// staging and for a public environment, and it takes no deploy lock.
package monitoring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/stack"
)

// Docker is what monitoring asks of Docker. *docker.Client has it.
type Docker interface {
	ComposeUp(ctx context.Context, vars []string, project, file string, limit time.Duration, stdout, stderr io.Writer) error
	ComposeDown(ctx context.Context, project string, stdout, stderr io.Writer) error
	ProjectContainers(ctx context.Context, project string) ([]string, error)
	RunningServiceContainers(ctx context.Context, project, service string) ([]string, error)
	ServiceContainer(ctx context.Context, id string) (docker.ServiceContainer, error)
	LogEnd(ctx context.Context, container string, count int, to io.Writer) error
	RunAttached(ctx context.Context, stdout, stderr io.Writer, args ...string) error
}

// Monitoring is the monitoring of one environment.
type Monitoring struct {
	docker         Docker
	name, stack    string
	files          fs.FS
	stdout, stderr io.Writer
}

// New is the monitoring of the environment of this name, whose main stack is
// stackName. files is the folder deploy/.
func New(d Docker, name, stackName string, files fs.FS, stdout, stderr io.Writer) *Monitoring {
	return &Monitoring{docker: d, name: name, stack: stackName, files: files, stdout: stdout, stderr: stderr}
}

const (
	// upLimit allows for Grafana's first start, on a new volume, which sets up
	// its database.
	upLimit = 180 * time.Second
	// logLimit is how long each container's log is given, and logLines how much
	// of it is shown.
	logLimit = 10 * time.Second
	logLines = 30
)

// configFile is a configuration file and the variable that carries its
// contents.
type configFile struct{ file, variable string }

// services are the services of monitoring.yaml, with the files each reads. The
// service loki takes its image from LOKI_IMAGE and the hash of its files from
// LOKI_CONFIG_HASH, and so on.
var services = []struct {
	name  string
	files []configFile
}{
	{"loki", []configFile{{"loki-config.yaml", "LOKI_CONFIG"}}},
	{"alloy", []configFile{{"alloy-config.alloy", "ALLOY_CONFIG"}}},
	{"prometheus", []configFile{{"prometheus.yaml", "PROMETHEUS_CONFIG"}}},
	{"grafana", []configFile{
		{"grafana.ini", "GRAFANA_CONFIG"},
		{"grafana-datasources.yaml", "GRAFANA_DATASOURCES"},
		{"grafana-dashboards.yaml", "GRAFANA_DASHBOARDS"},
		{"grafana-dashboard-monitoring.json", "GRAFANA_DASHBOARD_MONITORING"},
	}},
}

func (m *Monitoring) project() string { return m.stack + "-monitoring" }

func (m *Monitoring) log(format string, args ...any) {
	// That a line cannot be written changes nothing of what is done.
	_, _ = fmt.Fprintf(m.stderr, "monitoring: "+format+"\n", args...)
}

// Up starts the project, or updates it to the files, and waits until every
// container is ready. Run again with nothing changed, it replaces nothing. When
// it fails it prints the end of the log of each container that is not ready,
// and leaves them.
func (m *Monitoring) Up(ctx context.Context) error {
	port := grafanaPort(m.name)
	vars, err := m.variables(port)
	if err != nil {
		return err
	}
	if err := m.docker.ComposeUp(ctx, vars, m.project(), "monitoring.yaml", upLimit, m.stdout, m.stderr); err != nil {
		if ctx.Err() == nil {
			m.showUnready(ctx)
		}
		return fmt.Errorf("%s did not come up: %w", m.project(), err)
	}
	m.log("up: %s; Grafana is at http://localhost:%s on this host", m.project(), port)
	return nil
}

// grafanaPort is the port of the host's loopback that Grafana is on.
func grafanaPort(environment string) string {
	switch environment {
	case "local":
		return "3000"
	case "staging":
		return "3001"
	case "production":
		return "3002"
	default:
		return "3003"
	}
}

// variables are what monitoring.yaml reads, each as NAME=value.
//
// Each configuration file reaches its container through a variable, and a hash
// of a service's files, in a label, has Compose replace that service and no
// other when one changes. Linux allows one variable 128 KiB: a larger file,
// which only a dashboard could be, stops up.
func (m *Monitoring) variables(port string) ([]string, error) {
	list, err := m.list()
	if err != nil {
		return nil, err
	}
	vars := []string{"STACK=" + m.stack, "GRAFANA_PORT=" + port}
	for _, service := range services {
		image, err := upstream(list, service.name)
		if err != nil {
			return nil, err
		}
		// Over the hash of each file, so that text moved from one to the next
		// changes it.
		hash := sha256.New()
		for _, config := range service.files {
			body, err := fs.ReadFile(m.files, config.file)
			if err != nil {
				return nil, fmt.Errorf("reading a configuration file: %w", err)
			}
			vars = append(vars, config.variable+"="+string(body))
			sum := sha256.Sum256(body)
			hash.Write(sum[:])
		}
		prefix := strings.ToUpper(service.name)
		vars = append(vars,
			prefix+"_IMAGE="+image,
			prefix+"_CONFIG_HASH="+hex.EncodeToString(hash.Sum(nil))[:12])
	}
	return vars, nil
}

func (m *Monitoring) list() (string, error) {
	list, err := fs.ReadFile(m.files, "Dockerfile.upstream")
	if err != nil {
		return "", fmt.Errorf("reading the list of images: %w", err)
	}
	return string(list), nil
}

func upstream(list, name string) (string, error) {
	image, found := stack.Upstream(list, name)
	if !found {
		return "", fmt.Errorf("the file Dockerfile.upstream names no image %s", name)
	}
	return image, nil
}

// showUnready prints the end of the log of each container that is not running
// and healthy. What it cannot read it says, and goes on.
func (m *Monitoring) showUnready(ctx context.Context) {
	ids, err := m.docker.ProjectContainers(ctx, m.project())
	if err != nil {
		m.log("the containers of %s cannot be listed, so no log is shown: %v", m.project(), err)
		return
	}
	for _, id := range ids {
		container, err := m.docker.ServiceContainer(ctx, id)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.log("the container %s cannot be looked at: %v", id, err)
			continue
		}
		if container.Status == "running" && container.Health == "healthy" {
			continue
		}
		state := strings.TrimSpace(container.Status + " " + container.Health)
		m.log("%s is not ready (%s); the last lines of its log:", container.Service, state)
		limited, cancel := context.WithTimeout(ctx, logLimit)
		err = m.docker.LogEnd(limited, id, logLines, m.stderr)
		cancel()
		if err != nil && ctx.Err() == nil {
			m.log("the log of %s may be incomplete: %v", container.Service, err)
		}
	}
}

// Down removes the project's containers and networks and keeps its volumes, so
// that the logs and metrics are there at the next Up.
func (m *Monitoring) Down(ctx context.Context) error {
	if err := m.docker.ComposeDown(ctx, m.project(), m.stdout, m.stderr); err != nil {
		return err
	}
	m.log("down: %s; its volumes are kept", m.project())
	return nil
}

// Logs prints the lines of a service, or of a LogQL query, which begins with {
// and is taken as written. The flags go to `logcli query` as they are.
func (m *Monitoring) Logs(ctx context.Context, query string, flags []string) error {
	if !strings.HasPrefix(query, "{") {
		query = `{service="` + query + `"}`
	}
	running, err := m.docker.RunningServiceContainers(ctx, m.project(), "loki")
	if err != nil {
		return fmt.Errorf("looking for Loki's container: %w", err)
	}
	if len(running) == 0 {
		return fmt.Errorf("monitoring is not running for %s: start it with the deployer's monitoring %s up", m.name, m.name)
	}
	list, err := m.list()
	if err != nil {
		return err
	}
	logcli, err := upstream(list, "logcli")
	if err != nil {
		return err
	}
	// In the network namespace of Loki's container, so that it works whatever
	// networks Loki is on. Quiet, since the lines of a pull are not the log's.
	args := []string{
		"--quiet", "--network", "container:" + running[0], logcli,
		"--addr=http://127.0.0.1:3100", "query", query,
	}
	return m.docker.RunAttached(ctx, m.stdout, m.stderr, append(args, flags...)...)
}
