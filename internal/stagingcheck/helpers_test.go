//go:build staging

package stagingcheck

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/gen/compatibility"
)

const (
	siteURL        = "https://localhost:8443"
	sessionCookie  = "__Host-nommie_session"
	backendService = "nommie-local_backend"
	migrateService = "nommie-local-migrate_migrate"
	publishService = "nommie-local-publish_publish"
	getMePath      = "/api/nommie.v1.UserService/GetMe"
	watchUserPath  = "/api/nommie.v1.UserService/WatchUser"
)

// newTransport trusts every certificate: Caddy's own authority signs the one
// local staging serves, and nothing here trusts that authority. Compression
// is left to each test, which asks for it by header.
//
// It connects to 127.0.0.1 for a name under .localhost, such as the fake
// identity provider's. A browser does that by itself, but Go asks the
// system's resolver, which need not know the name.
func newTransport() *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if strings.HasSuffix(host, ".localhost") {
				address = net.JoinHostPort("127.0.0.1", port)
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
		TLSClientConfig:    &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // local staging's own certificate
		DisableCompression: true,
		DisableKeepAlives:  true,
	}
}

func newClient(jar http.CookieJar) *http.Client {
	return &http.Client{Transport: newTransport(), Jar: jar, Timeout: 30 * time.Second}
}

// getBody fetches a path of the site with no session.
func getBody(t *testing.T, path string, header http.Header) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, siteURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := newClient(nil).Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading GET %s: %v", path, err)
	}
	return resp, string(b)
}

type getMeReply struct {
	Code string `json:"code"`
	User struct {
		ID          string `json:"id"`
		DisplayName string `json:"displayName"`
	} `json:"user"`
}

// sendCompatibility gives a call of the API the compatibility number of the
// working tree, from which staging was built, as the page sends it.
func sendCompatibility(req *http.Request) {
	req.Header.Set(api.CompatibilityHeader, strconv.Itoa(compatibility.Number))
}

// compatibleTransport gives every request, of a call or a stream, the
// compatibility number a page sends.
type compatibleTransport struct{ next http.RoundTripper }

func (c compatibleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	sendCompatibility(r)
	return c.next.RoundTrip(r)
}

// getMe calls GetMe with the client's cookies.
func getMe(ctx context.Context, client *http.Client) (int, http.Header, getMeReply, error) {
	var reply getMeReply
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, siteURL+getMePath, strings.NewReader("{}"))
	if err != nil {
		return 0, nil, reply, err
	}
	req.Header.Set("Content-Type", "application/json")
	sendCompatibility(req)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, reply, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, resp.Header, reply, err
	}
	if err := json.Unmarshal(b, &reply); err != nil {
		return resp.StatusCode, resp.Header, reply, fmt.Errorf("decoding GetMe reply: %w", err)
	}
	return resp.StatusCode, resp.Header, reply, nil
}

// session is a signed-in client and the display name it signed in with.
type session struct {
	client *http.Client
	jar    http.CookieJar
	name   string
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// signIn makes the two requests of docs/sign-in.md for a fresh person. The
// name is short because display names are cut to 20 characters.
func signIn(ctx context.Context) (*session, error) {
	suffix, err := randomHex(4)
	if err != nil {
		return nil, err
	}
	name := "sc" + suffix
	email := name + "@example.test"
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	first := newClient(jar)
	first.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL+"/api/auth/sign-in", nil)
	if err != nil {
		return nil, err
	}
	resp, err := first.Do(req)
	if err != nil {
		return nil, fmt.Errorf("starting sign-in: %w", err)
	}
	_ = resp.Body.Close()
	location := resp.Header.Get("Location")
	if resp.StatusCode < 300 || resp.StatusCode > 399 || location == "" {
		return nil, fmt.Errorf("sign-in answered %d with no redirect", resp.StatusCode)
	}

	form := url.Values{"email": {email}, "name": {name}}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, location, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = newClient(jar).Do(req)
	if err != nil {
		return nil, fmt.Errorf("posting the sign-in form: %w", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return &session{client: newClient(jar), jar: jar, name: name}, nil
}

// One session is shared by the tests that need one: each sign-in costs two
// of the few requests a minute the sign-in endpoints allow from this address.
var (
	sharedOnce sync.Once
	sharedSess *session
	sharedErr  error
)

func sharedSession(t *testing.T) *session {
	t.Helper()
	sharedOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sharedSess, sharedErr = signIn(ctx)
	})
	if sharedErr != nil {
		t.Fatalf("signing in: %v", sharedErr)
	}
	return sharedSess
}

func hasSessionCookie(jar http.CookieJar) bool {
	u, err := url.Parse(siteURL)
	if err != nil {
		return false
	}
	for _, c := range jar.Cookies(u) {
		if c.Name == sessionCookie {
			return true
		}
	}
	return false
}

// docker runs the docker command with a limit, so that one that hangs fails
// its test and not the whole run. Standard output and error come back
// together.
func docker(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustDocker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := docker(30*time.Second, args...)
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// The labels by which Swarm marks a container with its service and its task.
const (
	serviceLabel = "com.docker.swarm.service.name"
	taskLabel    = "com.docker.swarm.task.id"
)

// taskLog is what one task's container logged, with the task's full id.
type taskLog struct {
	task string
	text string
}

// taskLogs reads the log of every container whose label has the value,
// stopped ones too: Swarm keeps those of the tasks it still lists. Arguments
// go to `docker logs`. After an error it goes on to the other containers, and
// returns what it read with the error.
//
// Each container is read by itself because `docker service logs` can stop
// partway through one task's log and say nothing of it, which would hide the
// very line a test looks for.
func taskLogs(label, value string, args ...string) ([]taskLog, error) {
	out, err := docker(30*time.Second, "ps", "--all", "--no-trunc", "--filter", "label="+label+"="+value,
		"--format", `{{.ID}} {{.Label "`+taskLabel+`"}}`)
	if err != nil {
		return nil, fmt.Errorf("listing the containers of %s: %w\n%s", value, err, out)
	}
	var logs []taskLog
	var errs []error
	for line := range strings.Lines(out) {
		container, task, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			errs = append(errs, fmt.Errorf("listing the containers of %s: unexpected line %q", value, line))
			continue
		}
		text, err := docker(30*time.Second, append(append([]string{"logs"}, args...), container)...)
		if err != nil {
			// Docker's own complaint is the last thing it prints.
			tail := strings.TrimSpace(text)
			tail = tail[strings.LastIndex(tail, "\n")+1:]
			errs = append(errs, fmt.Errorf("reading the log of task %s: %w: %s", task, err, tail))
		}
		logs = append(logs, taskLog{task: task, text: text})
	}
	return logs, errors.Join(errs...)
}

// mustTaskLogs is taskLogs for a test that needs at least one log, each whole.
func mustTaskLogs(t *testing.T, label, value string) []taskLog {
	t.Helper()
	logs, err := taskLogs(label, value)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 {
		t.Fatalf("no container of %s to read the log of", value)
	}
	return logs
}

// replicas returns the "running/wanted" column of `docker service ls` for
// the exact service name.
func replicas(t *testing.T, service string) string {
	t.Helper()
	out := mustDocker(t, "service", "ls", "--filter", "name="+service, "--format", "{{.Name}} {{.Replicas}}")
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == service {
			return f[1]
		}
	}
	t.Fatalf("service %s not listed:\n%s", service, out)
	return ""
}

// serviceTasks lists the ids of every task of a service, newest first.
func serviceTasks(t *testing.T, service string) []string {
	t.Helper()
	out := mustDocker(t, "service", "ps", "-q", "--no-trunc", service)
	return strings.Fields(out)
}

func jobIteration(t *testing.T, service string) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "service", "inspect", "--format", "{{.JobStatus.JobIteration.Index}}", service))
}

func taskState(t *testing.T, task string) string {
	t.Helper()
	return strings.TrimSpace(mustDocker(t, "inspect", "--format", "{{.Status.State}}", task))
}

// repoRoot is the repository root, found from the test's working directory,
// which is internal/stagingcheck.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// backendTag is the tag of the image the backend service runs.
func backendTag(t *testing.T) string {
	t.Helper()
	image := strings.TrimSpace(mustDocker(t, "service", "inspect", backendService,
		"--format", "{{.Spec.TaskTemplate.ContainerSpec.Image}}"))
	image, _, _ = strings.Cut(image, "@")
	_, tag, ok := strings.Cut(image, ":")
	if !ok || tag == "" {
		t.Fatalf("no tag in backend image %q", image)
	}
	return tag
}

// deploy runs deploy/scripts/deploy local with two backends on the tag the
// backend runs now, within the limit. extraEnv is added to the environment.
func deploy(t *testing.T, limit time.Duration, extraEnv ...string) (string, time.Duration, error) {
	t.Helper()
	return deployFrom(t, filepath.Join(repoRoot(t), "deploy"), limit, extraEnv...)
}

// deployFrom is deploy for the script and files in the given folder, which
// is a copy of deploy/ when a test needs to change a file without touching
// the checkout.
func deployFrom(t *testing.T, folder string, limit time.Duration, extraEnv ...string) (string, time.Duration, error) {
	t.Helper()
	tag := backendTag(t)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(folder, "scripts", "deploy"), "local")
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "IMAGE_TAG="+tag, "BACKEND_REPLICAS=2")
	cmd.Env = append(cmd.Env, extraEnv...)
	cmd.WaitDelay = 5 * time.Second
	start := time.Now()
	out, err := cmd.CombinedOutput()
	return string(out), time.Since(start), err
}

// copyDir copies the files of src into dst with their modes, so the deploy
// script stays executable.
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		// Files of values are never copied, so that a real one is not.
		if strings.HasSuffix(d.Name(), ".env") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatalf("copying %s: %v", src, err)
	}
}

// requireTwoBackends fails unless the backend service shows 2/2.
func requireTwoBackends(t *testing.T) {
	t.Helper()
	if got := replicas(t, backendService); got != "2/2" {
		t.Fatalf("backend replicas = %s, want 2/2", got)
	}
}

// containerInspect is what `docker inspect` says of a container that the
// tests of its hardening read.
type containerInspect struct {
	Config struct {
		User string
	}
	HostConfig struct {
		ReadonlyRootfs bool
		CapDrop        []string
		CapAdd         []string
		PortBindings   map[string]json.RawMessage
		Memory         int64
		PidsLimit      int64
		LogConfig      struct {
			Type   string
			Config map[string]string
		}
	}
	Mounts []struct {
		Type        string
		Destination string
		RW          bool
	}
	NetworkSettings struct {
		Ports    map[string][]struct{ HostPort string }
		Networks map[string]json.RawMessage
	}
}

// inspectContainer runs `docker inspect` of one container.
func inspectContainer(t *testing.T, id string) containerInspect {
	t.Helper()
	out := mustDocker(t, "inspect", id)
	var all []containerInspect
	if err := json.Unmarshal([]byte(out), &all); err != nil || len(all) != 1 {
		t.Fatalf("decoding docker inspect of %s: %v\n%s", id, err, out)
	}
	return all[0]
}

func runsAsRoot(user string) bool {
	name, _, _ := strings.Cut(user, ":")
	return name == "" || name == "0" || name == "root"
}
