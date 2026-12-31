package poller_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/poller"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

const (
	backendName   = "nommie-staging_backend"
	containerName = "nommie-staging-automatic-deploy"
	running       = "v2027.1.1"
	next          = "v2027.2.1"
)

func deployerImage(v string) string { return "reg/nommie-deployer:" + v }
func backendImage(c string) string  { return "reg/nommie-backend:" + c }

// checkAnswer is what one run of a version's check comes to.
type checkAnswer struct {
	output string
	err    error
	// hangs answers only once the context of the check has ended.
	hangs bool
}

func exit(code int, output string) checkAnswer {
	return checkAnswer{output: output, err: &docker.Error{Command: "docker run", Code: code, Message: "no"}}
}

// world is an environment, its registry and the images of its versions.
type world struct {
	service    docker.Service
	deployed   bool
	container  *docker.Container
	taken      bool
	record     *environment.Deployed
	schema     *schema.Record
	images     map[string]map[string]string
	tags       []string
	listFailed error
	// answers are given in turn, and the last one again after that. With
	// none, a check finds nothing lacking.
	answers []checkAnswer
	// hook runs as each call begins, with the number of calls of that
	// method so far. It may change the world, and an error fails the call.
	hook func(op string, n int) error

	calls  []string
	counts map[string]int
	// created and checksRemoved count the calls that did what they asked.
	created, checksRemoved int
	// lockTaken runs once the lock is taken, before TakeLock returns.
	lockTaken func()
	log       bytes.Buffer
	read      int
	poller    *poller.Poller
}

// newWorld is an environment deployed automatically as v2027.1.1, whose
// backend is of commit time 1000, with an empty registry and no schema record.
func newWorld() *world {
	w := &world{
		deployed: true,
		images:   map[string]map[string]string{},
		tags:     []string{"latest"},
		counts:   map[string]int{},
	}
	w.runs("run0", running, 1000)
	w.poller = poller.New(w, w.settings())
	return w
}

func (w *world) settings() poller.Settings {
	return poller.Settings{
		Name:        "staging",
		Accepts:     version.Releases,
		Interval:    time.Minute,
		CheckLimit:  30 * time.Second,
		RecordLimit: 10 * time.Second,
		Deployer:    deployerImage,
		Tags: func(ctx context.Context) ([]string, error) {
			if err := w.asked(ctx, "Tags", ""); err != nil {
				return nil, err
			}
			return slices.Clone(w.tags), w.listFailed
		},
		Log: &w.log,
	}
}

// look makes one look, and gives what it logged.
func (w *world) look() string {
	if err := w.poller.Run(context.Background(), true); err != nil {
		panic(fmt.Sprintf("a single look returned %v", err))
	}
	return w.logged()
}

// logged is what has been logged since it was last asked.
func (w *world) logged() string {
	out := w.log.String()[w.read:]
	w.read = w.log.Len()
	return out
}

// runs makes the backend run a commit, deployed automatically under a name.
func (w *world) runs(commit, name string, commitTime int) {
	labels := map[string]string{environment.StartedBy: environment.Automatic}
	if name != "" {
		labels[environment.Version] = name
	}
	replicas := 2
	w.service = docker.Service{Labels: labels, Image: backendImage(commit) + "@sha256:0123", Replicas: &replicas}
	w.images[backendImage(commit)] = map[string]string{environment.CommitTime: fmt.Sprint(commitTime)}
}

// publish makes a version's deployer, whose schema serves the backends from
// boundary on, and lists it.
func (w *world) publish(v string, commitTime, boundary int) {
	w.images[deployerImage(v)] = map[string]string{
		environment.CommitTime: fmt.Sprint(commitTime),
		"nommie.serves-from":   fmt.Sprintf("%d v2027.1.1 removal", boundary),
		"nommie.tags-as-held":  "no",
	}
	w.tags = append(w.tags, v)
}

// arrives is the deploy of a version that ran to its end.
func (w *world) arrives(v string, commitTime, boundary int) {
	w.runs("commit-of-"+v, v, commitTime)
	w.schema = &schema.Record{Tag: "x", CommitTime: int64(commitTime), BoundaryTime: int64(boundary), BoundaryName: running, Reason: schema.Removal}
	if w.container != nil {
		w.container.Status = "exited"
	}
}

func (w *world) hold(reason string) {
	w.service.Labels = maps.Clone(w.service.Labels)
	w.service.Labels[environment.StartedBy] = environment.Manual
	if reason != "" {
		w.service.Labels[environment.HeldFor] = reason
	}
}

func (w *world) resume() {
	w.service.Labels = maps.Clone(w.service.Labels)
	w.service.Labels[environment.StartedBy] = environment.Automatic
	delete(w.service.Labels, environment.HeldFor)
}

// asked records a call. As the docker client does, it fails one whose context
// has ended.
func (w *world) asked(ctx context.Context, op, args string) error {
	w.calls = append(w.calls, strings.TrimSpace(op+" "+args))
	w.counts[op]++
	if w.hook != nil {
		if err := w.hook(op, w.counts[op]); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// made are the calls of these methods, in their order.
func (w *world) made(ops ...string) []string {
	var out []string
	for _, call := range w.calls {
		op, _, _ := strings.Cut(call, " ")
		if slices.Contains(ops, op) {
			out = append(out, call)
		}
	}
	return out
}

// changes are the calls that change the swarm or the database.
func (w *world) changes() []string {
	return w.made("Hold", "StoreHold", "TakeLock", "ReleaseLock", "CreateAutomatic",
		"RecordAutomatic", "RestoreAutomatic", "StartAutomatic", "RemoveAutomatic")
}

func (w *world) starts() int { return w.counts["StartAutomatic"] }

func (w *world) recorded() string {
	if w.record == nil {
		return ""
	}
	return w.record.Version
}

func (w *world) status() string {
	if w.container == nil {
		return ""
	}
	return w.container.Status
}

func (w *world) Backend() string         { return backendName }
func (w *world) DeployContainer() string { return containerName }

func (w *world) BackendService(ctx context.Context) (docker.Service, bool, error) {
	if err := w.asked(ctx, "BackendService", ""); err != nil {
		return docker.Service{}, false, err
	}
	if !w.deployed {
		return docker.Service{}, false, nil
	}
	service := w.service
	service.Labels = maps.Clone(service.Labels)
	return service, true, nil
}

func (w *world) Hold(ctx context.Context, reason string) error {
	if err := w.asked(ctx, "Hold", reason); err != nil {
		return err
	}
	w.hold(reason)
	return nil
}

func (w *world) StoreHold(ctx context.Context, v, reason string) error {
	return w.asked(ctx, "StoreHold", v+" "+reason)
}

func (w *world) SchemaRecord(ctx context.Context, _ time.Duration) (schema.Record, bool, error) {
	if err := w.asked(ctx, "SchemaRecord", ""); err != nil {
		return schema.Record{}, false, err
	}
	if w.schema == nil {
		return schema.Record{}, false, nil
	}
	return *w.schema, true, nil
}

func (w *world) Locked(ctx context.Context) (bool, error) {
	if err := w.asked(ctx, "Locked", ""); err != nil {
		return false, err
	}
	return w.taken, nil
}

func (w *world) TakeLock(ctx context.Context, what string) (string, error) {
	if err := w.asked(ctx, "TakeLock", what); err != nil {
		return "", err
	}
	if w.taken {
		return "", &environment.BusyError{Environment: "staging", Since: "now", By: "another"}
	}
	w.taken = true
	if w.lockTaken != nil {
		w.lockTaken()
	}
	return "lock-1", nil
}

// ReleaseLock goes on whatever becomes of ctx.
func (w *world) ReleaseLock(_ context.Context, id string) error {
	if err := w.asked(context.Background(), "ReleaseLock", id); err != nil {
		return err
	}
	w.taken = false
	return nil
}

func (w *world) Pull(ctx context.Context, image string) error {
	return w.asked(ctx, "Pull", image)
}

func (w *world) ImageLabels(ctx context.Context, image string) (map[string]string, error) {
	if err := w.asked(ctx, "ImageLabels", image); err != nil {
		return nil, err
	}
	image, _, _ = strings.Cut(image, "@")
	labels, ok := w.images[image]
	if !ok {
		return nil, &docker.Error{Command: "docker image inspect", Code: 1, Message: "no such image"}
	}
	return maps.Clone(labels), nil
}

func (w *world) Check(ctx context.Context, image string) (string, error) {
	if err := w.asked(ctx, "Check", image); err != nil {
		return "", err
	}
	if len(w.answers) == 0 {
		return "", nil
	}
	answer := w.answers[0]
	if len(w.answers) > 1 {
		w.answers = w.answers[1:]
	}
	if answer.hangs {
		<-ctx.Done()
		return "", &docker.Error{Command: "docker run", Code: -1}
	}
	return answer.output, answer.err
}

func (w *world) RemoveCheck(ctx context.Context) error {
	err := w.asked(ctx, "RemoveCheck", "")
	if err == nil {
		w.checksRemoved++
	}
	return err
}

func (w *world) LastAutomatic(ctx context.Context) (environment.Deployed, bool, error) {
	if err := w.asked(ctx, "LastAutomatic", ""); err != nil {
		return environment.Deployed{}, false, err
	}
	if w.record == nil {
		return environment.Deployed{}, false, nil
	}
	return *w.record, true, nil
}

func (w *world) RecordAutomatic(ctx context.Context, v string, at time.Time) error {
	if err := w.asked(ctx, "RecordAutomatic", v); err != nil {
		return err
	}
	w.record = &environment.Deployed{At: at.UTC().Format("2006-01-02T15:04:05Z"), Version: v}
	return nil
}

func (w *world) RestoreAutomatic(ctx context.Context, before environment.Deployed, found bool) error {
	args := "none"
	if found {
		args = before.Version
	}
	if err := w.asked(ctx, "RestoreAutomatic", args); err != nil {
		return err
	}
	w.record = nil
	if found {
		w.record = &before
	}
	return nil
}

func (w *world) AutomaticContainer(ctx context.Context) (docker.Container, bool, error) {
	if err := w.asked(ctx, "AutomaticContainer", ""); err != nil {
		return docker.Container{}, false, err
	}
	if w.container == nil {
		return docker.Container{}, false, nil
	}
	return *w.container, true, nil
}

func (w *world) CreateAutomatic(ctx context.Context, image, v string) error {
	if err := w.asked(ctx, "CreateAutomatic", image+" "+v); err != nil {
		return err
	}
	if w.container != nil {
		return errors.New("the name is in use")
	}
	w.created++
	w.container = &docker.Container{Status: "created", Labels: map[string]string{environment.AutomaticDeploy: v}}
	return nil
}

func (w *world) StartAutomatic(ctx context.Context) error {
	if err := w.asked(ctx, "StartAutomatic", ""); err != nil {
		return err
	}
	if w.container == nil {
		return errors.New("no such container")
	}
	w.container.Status = "running"
	return nil
}

func (w *world) RemoveAutomatic(ctx context.Context) error {
	if err := w.asked(ctx, "RemoveAutomatic", ""); err != nil {
		return err
	}
	if w.container == nil || w.container.Status == "running" {
		return errors.New("cannot remove")
	}
	w.container = nil
	return nil
}
