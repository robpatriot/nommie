//go:build staging

package stagingcheck

import (
	"encoding/json"
	"fmt"
	mathrand "math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests read which networks the site's services are on, and then try
// what can and cannot be reached over them: from Caddy's own container, and
// from a temporary service on each network, since a network that is not
// attachable is joined by a service alone.

const (
	siteStack       = "nommie-local"
	dataNetwork     = siteStack + "_default"
	edgeNetwork     = siteStack + "_edge"
	pollerNetwork   = siteStack + "_poller"
	publishNetwork  = siteStack + "-publish_default"
	grafanaShared   = siteStack + "-grafana"
	gatewayBridge   = "docker_gwbridge"
	fakeIDPService  = siteStack + "_fakeidp"
	pollerService   = siteStack + "_poller"
	postgresPortNo  = "5432"
	backendPortNo   = "8080"
	signInPathAsked = "/api/auth/sign-in"
)

// networkDescription is what `docker network inspect` says of a network.
type networkDescription struct {
	ID         string `json:"Id"`
	Attachable bool
	Internal   bool
	IPAM       struct {
		Config []struct{ Subnet string }
	}
	Containers map[string]struct {
		Name        string
		IPv4Address string
	}
}

func describeNetwork(t *testing.T, name string) networkDescription {
	t.Helper()
	out := mustDocker(t, "network", "inspect", name)
	var all []networkDescription
	if err := json.Unmarshal([]byte(out), &all); err != nil || len(all) != 1 {
		t.Fatalf("decoding docker network inspect of %s: %v\n%s", name, err, out)
	}
	return all[0]
}

// containerAddresses is a container's address on each of its networks and the
// id of its network sandbox.
type containerAddresses struct {
	NetworkSettings struct {
		SandboxID string
		Networks  map[string]struct{ IPAddress string }
	}
}

func addressesOf(t *testing.T, id string) containerAddresses {
	t.Helper()
	out := mustDocker(t, "inspect", id)
	var all []containerAddresses
	if err := json.Unmarshal([]byte(out), &all); err != nil || len(all) != 1 {
		t.Fatalf("decoding docker inspect of %s: %v\n%s", id, err, out)
	}
	return all[0]
}

// addressOn is the container's address on the network.
func addressOn(t *testing.T, id, network string) string {
	t.Helper()
	address := addressesOf(t, id).NetworkSettings.Networks[network].IPAddress
	if address == "" {
		t.Fatalf("container %s has no address on %s", id, network)
	}
	return address
}

// gatewayAddress is the container's address on Docker's own bridge, which
// `docker inspect` of the container does not give: the bridge lists it by the
// start of the container's sandbox id.
func gatewayAddress(t *testing.T, id string) string {
	t.Helper()
	address := gatewayAddressIfAny(t, id)
	if address == "" {
		t.Fatalf("%s lists no address of container %s", gatewayBridge, id)
	}
	return address
}

// gatewayAddressIfAny is gatewayAddress, or "" when the bridge lists none for
// the container.
func gatewayAddressIfAny(t *testing.T, id string) string {
	t.Helper()
	sandbox := addressesOf(t, id).NetworkSettings.SandboxID
	if len(sandbox) < 12 {
		t.Fatalf("container %s has the sandbox id %q", id, sandbox)
	}
	name := "gateway_" + sandbox[:12]
	for key, c := range describeNetwork(t, gatewayBridge).Containers {
		if key == name || c.Name == name {
			address, _, _ := strings.Cut(c.IPv4Address, "/")
			return address
		}
	}
	return ""
}

// hasDefaultRoute reads the container's IPv4 routes from the kernel, which
// needs nothing of the image but cat and sends nothing anywhere.
func hasDefaultRoute(t *testing.T, id string) bool {
	t.Helper()
	out := mustDocker(t, "exec", id, "cat", "/proc/net/route")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	// Without the header this is not the table, and no route in it would
	// prove nothing.
	if header := strings.Fields(lines[0]); len(header) < 8 || header[1] != "Destination" || header[7] != "Mask" {
		t.Fatalf("/proc/net/route of container %s is not a route table:\n%s", id, out)
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			t.Fatalf("unreadable route of container %s: %q", id, line)
		}
		if fields[1] == "00000000" && fields[7] == "00000000" {
			return true
		}
	}
	return false
}

// serviceAddress is the service's own address on the network.
func serviceAddress(t *testing.T, service, network string) string {
	t.Helper()
	id := describeNetwork(t, network).ID
	out := mustDocker(t, "service", "inspect", "--format", "{{json .Endpoint.VirtualIPs}}", service)
	var all []struct{ NetworkID, Addr string }
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		t.Fatalf("decoding the addresses of %s: %v\n%s", service, err, out)
	}
	for _, v := range all {
		if v.NetworkID == id {
			address, _, _ := strings.Cut(v.Addr, "/")
			return address
		}
	}
	t.Fatalf("%s has no address on %s: %s", service, network, out)
	return ""
}

// backendContainers are the running containers of the two backends.
func backendContainers(t *testing.T) []string {
	t.Helper()
	ids := hardenedContainers(t, backendService, false)
	if len(ids) != 2 {
		t.Fatalf("running backend containers = %v, want 2", ids)
	}
	return ids
}

func caddyImage(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "service", "inspect",
		"--format", "{{.Spec.TaskTemplate.ContainerSpec.Image}}", caddyService))
}

// startProbes runs a temporary service on each network, from Caddy's image,
// which is on the host and has a shell, nc and wget. It returns the container
// of each, by network. They are removed when the test ends, and their
// containers waited for, since a network in use is not removed by a take-down.
func startProbes(t *testing.T, networks ...string) map[string]string {
	t.Helper()
	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	image := caddyImage(t)
	names := make([]string, len(networks))
	for i := range networks {
		names[i] = fmt.Sprintf("nommie-probe-%s-%d", suffix, i)
	}
	t.Cleanup(func() { removeProbes(t, names) })

	failures := make([]string, len(networks))
	var wg sync.WaitGroup
	for i, network := range networks {
		wg.Go(func() {
			out, err := docker(60*time.Second, "service", "create", "--quiet", "--detach", "--no-resolve-image",
				"--name", names[i], "--network", network, "--entrypoint", "sleep", image, "3600")
			if err != nil {
				failures[i] = fmt.Sprintf("a service on %s: %v\n%s", network, err, out)
			}
		})
	}
	wg.Wait()
	for _, failure := range failures {
		if failure != "" {
			t.Fatal(failure)
		}
	}

	containers := map[string]string{}
	deadline := time.Now().Add(60 * time.Second)
	for i, network := range networks {
		for {
			ids := strings.Fields(mustDocker(t, "ps", "-q", "--no-trunc", "--filter", "status=running",
				"--filter", "label=com.docker.swarm.service.name="+names[i]))
			if len(ids) == 1 {
				containers[network] = ids[0]
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the service on %s has no running container within 60s:\n%s", network,
					mustDocker(t, "service", "ps", "--no-trunc", names[i]))
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	return containers
}

func removeProbes(t *testing.T, names []string) {
	t.Helper()
	// One that was never made makes the command fail, and the others are
	// removed all the same: what is left is what the wait below finds.
	out, err := docker(60*time.Second, append([]string{"service", "rm"}, names...)...)
	deadline := time.Now().Add(60 * time.Second)
	for _, name := range names {
		for {
			ids, listErr := docker(30*time.Second, "ps", "-aq", "--filter", "label=com.docker.swarm.service.name="+name)
			if listErr == nil && strings.TrimSpace(ids) == "" {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("the container of %s is not gone within 60s (service rm: %v\n%s)", name, err, out)
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// reach is something tried from a container: a name looked up, when port is
// empty, or else a TCP connection.
type reach struct {
	host, port string
}

func (r reach) String() string {
	if r.port == "" {
		return "resolving the name " + r.host
	}
	return "connecting to " + r.host + " port " + r.port
}

// attempts is what is tried from one container, and whether all of it is to
// succeed or all of it to fail.
type attempts struct {
	from, container string
	tried           []reach
}

// reachScript tries each of its arguments at once and prints each with its
// exit status.
const reachScript = `for target in "$@"; do
  (
    set -- $target
    if [ $# -eq 1 ]; then getent hosts "$1" >/dev/null 2>&1; else nc -w 2 "$1" "$2" </dev/null >/dev/null 2>&1; fi
    echo "$target=$?"
  ) &
done
wait`

// requireReach makes every attempt, from all the containers at once, and
// fails for each that does not end as wanted.
func requireReach(t *testing.T, succeed bool, all []attempts) {
	t.Helper()
	outputs := make([]string, len(all))
	errs := make([]error, len(all))
	var wg sync.WaitGroup
	for i, a := range all {
		args := []string{"exec", a.container, "sh", "-c", reachScript, "sh"}
		for _, r := range a.tried {
			args = append(args, strings.TrimSpace(r.host+" "+r.port))
		}
		wg.Go(func() { outputs[i], errs[i] = docker(30*time.Second, args...) })
	}
	wg.Wait()

	for i, a := range all {
		if errs[i] != nil {
			t.Fatalf("trying from %s: %v\n%s", a.from, errs[i], outputs[i])
		}
		codes := map[string]int{}
		for _, line := range strings.Split(outputs[i], "\n") {
			target, code, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok {
				continue
			}
			n, err := strconv.Atoi(code)
			if err != nil {
				t.Fatalf("trying from %s: unreadable line %q", a.from, line)
			}
			codes[target] = n
		}
		for _, r := range a.tried {
			code, ok := codes[strings.TrimSpace(r.host+" "+r.port)]
			switch {
			case !ok:
				t.Errorf("from %s, %s gave no result:\n%s", a.from, r, outputs[i])
			case code == 126 || code == 127:
				t.Fatalf("from %s, the command for %s cannot be run", a.from, r)
			case succeed && code != 0:
				t.Errorf("from %s, %s failed (exit %d), want success", a.from, r, code)
			case !succeed && code == 0:
				t.Errorf("from %s, %s succeeded, want failure", a.from, r)
			}
		}
	}
}

// requireNetworks fails unless the container is on exactly the networks,
// Docker's own bridge aside.
func requireNetworks(t *testing.T, what, id string, want ...string) {
	t.Helper()
	var got []string
	for name := range inspectContainer(t, id).NetworkSettings.Networks {
		if name != gatewayBridge {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s is on %v, want exactly %v", what, got, want)
	}
}

func requireEachOnItsNetworks(t *testing.T) {
	for _, s := range []struct {
		service  string
		job      bool
		networks []string
	}{
		{service: postgresService, networks: []string{dataNetwork}},
		{service: backendService, networks: []string{dataNetwork, edgeNetwork}},
		{service: caddyService, networks: []string{edgeNetwork, grafanaShared}},
		{service: fakeIDPService, networks: []string{edgeNetwork, grafanaShared}},
		{service: migrateService, job: true, networks: []string{dataNetwork}},
		{service: publishService, job: true, networks: []string{publishNetwork}},
	} {
		for _, id := range hardenedContainers(t, s.service, s.job) {
			requireNetworks(t, "a container of "+s.service, id, slices.Clone(s.networks)...)
		}
	}

	out := mustDocker(t, "service", "inspect", "--format", "{{json .Spec.TaskTemplate.Networks}}", pollerService)
	var named []struct{ Target string }
	if err := json.Unmarshal([]byte(out), &named); err != nil {
		t.Fatalf("decoding the networks of %s: %v\n%s", pollerService, err, out)
	}
	if want := describeNetwork(t, pollerNetwork).ID; len(named) != 1 || named[0].Target != want {
		t.Errorf("%s names the networks %s, want %s (%s) alone", pollerService, strings.TrimSpace(out), pollerNetwork, want)
	}
}

func requireNoNetworkAttachable(t *testing.T) {
	for _, name := range []string{dataNetwork, edgeNetwork, pollerNetwork, publishNetwork} {
		if describeNetwork(t, name).Attachable {
			t.Errorf("%s is attachable", name)
		}
	}

	suffix, err := randomHex(4)
	if err != nil {
		t.Fatal(err)
	}
	name := "nommie-probe-run-" + suffix
	t.Cleanup(func() { _, _ = docker(30*time.Second, "rm", "--force", name) })
	out, err := docker(60*time.Second, "run", "--rm", "--name", name, "--pull", "never",
		"--network", dataNetwork, "--entrypoint", "true", caddyImage(t))
	switch {
	case err == nil:
		t.Errorf("docker run --network %s was not refused:\n%s", dataNetwork, out)
	case !strings.Contains(out, "attachable"):
		t.Errorf("docker run --network %s failed for another reason than the network not being attachable: %v\n%s",
			dataNetwork, err, out)
	}
}

// requireInternalNetworks fails unless the data network and the publish
// step's are internal, and the edge network and the poller's are not.
func requireInternalNetworks(t *testing.T) {
	for _, n := range []struct {
		name     string
		internal bool
	}{
		{dataNetwork, true},
		{publishNetwork, true},
		{edgeNetwork, false},
		{pollerNetwork, false},
	} {
		if got := describeNetwork(t, n.name).Internal; got != n.internal {
			t.Errorf("%s has internal = %t, want %t", n.name, got, n.internal)
		}
	}
}

// requireBackendsTrustTheEdgeRange fails unless each backend's
// TRUSTED_PROXIES is the edge network's one range.
func requireBackendsTrustTheEdgeRange(t *testing.T) {
	config := describeNetwork(t, edgeNetwork).IPAM.Config
	if len(config) != 1 || config[0].Subnet == "" {
		t.Fatalf("%s has the ranges %+v, want one", edgeNetwork, config)
	}
	for _, id := range backendContainers(t) {
		if got := containerVariable(t, id, "TRUSTED_PROXIES"); got != config[0].Subnet {
			t.Errorf("TRUSTED_PROXIES of a backend = %q, want the range of %s, %q", got, edgeNetwork, config[0].Subnet)
		}
	}
}

func containerVariable(t *testing.T, id, variable string) string {
	t.Helper()
	out := mustDocker(t, "inspect", "--format", "{{range .Config.Env}}{{println .}}{{end}}", id)
	for _, line := range strings.Split(out, "\n") {
		if value, ok := strings.CutPrefix(line, variable+"="); ok {
			return value
		}
	}
	t.Fatalf("container %s has no %s", id, variable)
	return ""
}

// signInScript sends one sign-in request for each argument after the first,
// all at once, to the backend at the first argument, each with that argument
// as its X-Forwarded-For, and prints each answer's status line. The request
// is written by hand so that no redirect is followed.
const signInScript = `address=$1
shift
for forwarded in "$@"; do
  {
    printf 'GET ` + signInPathAsked + ` HTTP/1.1\r\nHost: backend\r\nX-Forwarded-For: %s\r\nConnection: close\r\n\r\n' "$forwarded"
    sleep 2
  } | nc -w 5 "$address" ` + backendPortNo + ` | head -n 1 &
done
wait`

// signInStatuses counts the statuses of count sign-in requests sent at once
// from the container to the backend at the address. Each names a different
// caller, in a block of the range kept for benchmarks chosen at random, so
// that no run meets the callers of an earlier one.
func signInStatuses(t *testing.T, container, address string, count int) map[int]int {
	t.Helper()
	if count > 254 {
		t.Fatalf("%d requests are more than one block of addresses holds", count)
	}
	second, third := 18+mathrand.IntN(2), mathrand.IntN(256)
	args := []string{"exec", container, "sh", "-c", signInScript, "sh", address}
	for i := range count {
		args = append(args, fmt.Sprintf("198.%d.%d.%d", second, third, i+1))
	}
	out := mustDocker(t, args...)
	statuses := map[int]int{}
	total := 0
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
			continue
		}
		status, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatalf("unreadable status line %q", line)
		}
		statuses[status]++
		total++
	}
	if total != count {
		t.Fatalf("%d of %d sign-in requests were answered:\n%s", total, count, out)
	}
	return statuses
}

// The site's services share a network only with those they work with, a back
// end believes the forwarding header only from the network it shares with
// Caddy, no network of the site can be joined by hand, and the data network
// gives a container on it alone no way out.
func TestSiteNetworksKeepServicesApart(t *testing.T) {
	requireTwoBackends(t)

	t.Run("each container is on its service's networks alone", requireEachOnItsNetworks)
	t.Run("no network can be joined by hand", requireNoNetworkAttachable)
	t.Run("the data and publish networks alone are internal", requireInternalNetworks)
	t.Run("the backends trust the edge network's range", requireBackendsTrustTheEdgeRange)

	probes := startProbes(t, dataNetwork, edgeNetwork, pollerNetwork, publishNetwork)
	backends := backendContainers(t)
	postgres := runningContainer(t, postgresService)

	postgresByAddress := []reach{
		{serviceAddress(t, postgresService, dataNetwork), postgresPortNo},
		{addressOn(t, postgres, dataNetwork), postgresPortNo},
	}
	// The backends' addresses on each network they are on.
	backendsOn := map[string][]reach{}
	for _, network := range []string{dataNetwork, edgeNetwork} {
		backendsOn[network] = []reach{{serviceAddress(t, backendService, network), backendPortNo}}
		for _, id := range backends {
			backendsOn[network] = append(backendsOn[network], reach{addressOn(t, id, network), backendPortNo})
		}
	}

	t.Run("those that work together reach each other", func(t *testing.T) {
		data := []reach{{host: "postgres"}, {"postgres", postgresPortNo}}
		data = append(data, postgresByAddress...)
		data = append(data, backendsOn[dataNetwork]...)
		requireReach(t, true, []attempts{
			{"a container on " + dataNetwork, probes[dataNetwork], data},
			{"a container on " + edgeNetwork, probes[edgeNetwork],
				append([]reach{{"backend", backendPortNo}}, backendsOn[edgeNetwork]...)},
		})
	})

	t.Run("a container on the data network alone has no way out", func(t *testing.T) {
		for _, c := range []struct{ what, id string }{
			{"Postgres", postgres},
			{"a container on " + dataNetwork, probes[dataNetwork]},
		} {
			if hasDefaultRoute(t, c.id) {
				t.Errorf("%s has a default route", c.what)
			}
			if address := gatewayAddressIfAny(t, c.id); address != "" {
				t.Errorf("%s has the address %s on %s", c.what, address, gatewayBridge)
			}
		}
		// The controls: that a way out is seen where there is one.
		if !hasDefaultRoute(t, probes[edgeNetwork]) {
			t.Errorf("a container on %s has no default route", edgeNetwork)
		}
		for _, id := range backends {
			gatewayAddress(t, id)
		}
	})

	t.Run("Postgres is reached only from the data network", func(t *testing.T) {
		tried := append([]reach{{host: "postgres"}}, postgresByAddress...)
		all := []attempts{{"Caddy's container", runningContainer(t, caddyService), tried}}
		for _, network := range []string{edgeNetwork, pollerNetwork, publishNetwork} {
			all = append(all, attempts{"a container on " + network, probes[network], tried})
		}
		requireReach(t, false, all)
	})

	t.Run("the poller and the publish step reach no backend", func(t *testing.T) {
		tried := []reach{{"backend", backendPortNo}}
		tried = append(tried, backendsOn[dataNetwork]...)
		tried = append(tried, backendsOn[edgeNetwork]...)
		for _, id := range backends {
			tried = append(tried, reach{gatewayAddress(t, id), backendPortNo})
		}
		requireReach(t, false, []attempts{
			{"a container on " + pollerNetwork, probes[pollerNetwork], tried},
			{"a container on " + publishNetwork, probes[publishNetwork], tried},
		})
	})

	t.Run("a backend believes the forwarding header from the edge network alone", func(t *testing.T) {
		backend := backends[0]
		burst, err := strconv.Atoi(containerVariable(t, backend, "SIGN_IN_BURST"))
		if err != nil || burst < 1 {
			t.Fatalf("SIGN_IN_BURST = %d, %v", burst, err)
		}
		count := burst + 20

		believed := signInStatuses(t, probes[edgeNetwork], addressOn(t, backend, edgeNetwork), count)
		if believed[302]+believed[303] != count {
			t.Errorf("from %s, %d sign-in requests of different callers were answered %v (status: count), want every one let through",
				edgeNetwork, count, believed)
		}

		ignored := signInStatuses(t, probes[dataNetwork], addressOn(t, backend, dataNetwork), count)
		if ignored[429] == 0 || ignored[302]+ignored[303]+ignored[429] != count {
			t.Errorf("from %s, %d sign-in requests of different callers were answered %v (status: count), want redirects and then 429",
				dataNetwork, count, ignored)
		}
	})
}

// A deploy of the same images over a running site replaces no task of the
// services that stay up, and runs both jobs again.
func TestDeployOfTheSameImagesReplacesNoTask(t *testing.T) {
	requireTwoBackends(t)
	unchanged := false
	restoreAfter(t, &unchanged)

	services := []string{postgresService, backendService, caddyService, fakeIDPService}
	tasks := func(service string) []string {
		ids := wantedTasks(t, service)
		slices.Sort(ids)
		return ids
	}
	before := map[string][]string{}
	for _, service := range services {
		before[service] = tasks(service)
		if len(before[service]) == 0 {
			t.Fatalf("%s has no task", service)
		}
	}
	jobs := []string{migrateService, publishService}
	runs := map[string]string{}
	for _, job := range jobs {
		runs[job] = jobIteration(t, job)
	}

	if out, _, err := deploy(t, 5*time.Minute); err != nil {
		t.Fatalf("a second deploy of the same images: %v\n%s", err, out)
	}

	for _, service := range services {
		if after := tasks(service); !slices.Equal(after, before[service]) {
			t.Errorf("the tasks of %s changed:\nbefore %v\nafter  %v", service, before[service], after)
		}
	}
	for _, job := range jobs {
		if got := jobIteration(t, job); got == runs[job] {
			t.Errorf("%s is still at run %s: the job did not run again", job, got)
		}
	}
	requireTwoBackends(t)
	unchanged = true
}
