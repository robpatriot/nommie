// Package poller deploys the newest version an environment's database can take
// once it is in the registry, with no command run on the machine.
//
// It runs as the service nommie-<environment>_poller, from the deployer's
// image of the version deployed, with the host's Docker socket. At each
// interval it looks once, and either starts one deploy or says why not.
//
// It considers the accepted versions above both the version running, by the
// name it was deployed as, and the one last started automatically, from the
// highest down. One whose deploy the schema could not serve is passed over, and
// considered again at the next look: once a version between has been
// deployed, it may be reached.
//
// Before the first version that may be deployed is, its own deployer says
// whether the environment has the stored values and the secrets it needs: only
// that version knows. If something is missing the poller holds the
// environment, as a deploy by a person does, until the deployer's resume.
// Nothing is recorded, so once a person has put it right the version is checked
// again and deployed. A lower version is not tried instead: that would hide
// that the newest waits for a person.
//
// A deploy is a container of the version's own deployer, which outlives the
// poller that it replaces. The version is recorded before the container is
// started, and a version recorded is never started again, so one whose deploy
// fails is not tried again, nor is any below it. The container is kept, for its
// exit code and its log, until the next automatic deploy removes it. Nothing
// but check and up may be asked of that deployer: it is of another commit than
// this one.
//
// The backend's image is tagged last when a version is published, so its tag
// means that the other images are in the registry.
package poller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/schema"
	"github.com/robpatriot/nommie/internal/deployer/version"
)

// Environment is what the poller asks and changes of an environment.
// *environment.Environment is one, and says what each method does.
type Environment interface {
	Backend() string
	BackendService(ctx context.Context) (service docker.Service, found bool, err error)
	Hold(ctx context.Context, reason string) error
	StoreHold(ctx context.Context, version, reason string) error
	SchemaRecord(ctx context.Context, limit time.Duration) (record schema.Record, found bool, err error)

	Locked(ctx context.Context) (bool, error)
	TakeLock(ctx context.Context, what string) (id string, err error)
	ReleaseLock(ctx context.Context, id string) error

	Pull(ctx context.Context, image string) error
	ImageLabels(ctx context.Context, image string) (map[string]string, error)
	Check(ctx context.Context, image string) (output string, err error)
	RemoveCheck(ctx context.Context) error

	LastAutomatic(ctx context.Context) (record environment.Deployed, found bool, err error)
	RecordAutomatic(ctx context.Context, version string, at time.Time) error
	RestoreAutomatic(ctx context.Context, before environment.Deployed, found bool) error

	DeployContainer() string
	AutomaticContainer(ctx context.Context) (container docker.Container, found bool, err error)
	CreateAutomatic(ctx context.Context, image, version string) error
	StartAutomatic(ctx context.Context) error
	RemoveAutomatic(ctx context.Context) error
}

// Settings are how a poller works.
type Settings struct {
	// Name is the environment's.
	Name    string
	Accepts version.Accepts
	// Interval is the wait between two looks, CheckLimit the time a version's
	// check is given, and RecordLimit that of each question for the schema
	// record.
	Interval, CheckLimit, RecordLimit time.Duration
	// Deployer names the deployer's image of a version.
	Deployer func(version string) string
	// Tags lists the tags of the backend's image in the registry.
	Tags func(ctx context.Context) ([]string, error)
	// Log is given what the looks find, one line for each message.
	Log io.Writer
}

// Poller looks at one environment, again and again.
type Poller struct {
	Settings
	env Environment
	// learnt holds what the images that earlier looks pulled say. A version's
	// images never change, so a later look need not pull one again.
	learnt map[string]Build
	// last is the last message, which is not repeated.
	last string
}

// New makes a poller of an environment.
func New(env Environment, settings Settings) *Poller {
	return &Poller{Settings: settings, env: env, learnt: map[string]Build{}}
}

// Run looks, and unless once is set looks again after each interval, until ctx
// ends. The error is then its cause.
func (p *Poller) Run(ctx context.Context, once bool) error {
	for {
		p.look(ctx)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if once {
			return nil
		}
		wait := time.NewTimer(p.Interval)
		select {
		case <-wait.C:
		case <-ctx.Done():
			wait.Stop()
			return context.Cause(ctx)
		}
	}
}

// removeLimit is how long the removal of a check's container is given. Swarm
// kills the poller 10 seconds after it asks it to stop.
const removeLimit = 3 * time.Second

// look is one look. A step that ends it has said why, or was ended by ctx,
// which needs no message.
type look struct {
	*Poller
	// passed says which versions were passed over and why. It begins every
	// message that follows.
	passed string
	// unanswered says that a check gave no answer, so that its container
	// may be there still.
	unanswered bool
}

func (p *Poller) look(ctx context.Context) {
	l := &look{Poller: p}
	defer func() {
		// A name left behind would refuse the next check. Only now, when a
		// lock taken for a hold is released: one left behind never expires.
		if l.unanswered {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), removeLimit)
			defer cancel()
			_ = p.env.RemoveCheck(ctx)
		}
	}()

	service, ok := l.free(ctx)
	if !ok {
		return
	}
	container, found, err := p.env.AutomaticContainer(ctx)
	if err != nil {
		l.unreachable(ctx, err)
		return
	}
	switch container.Status {
	case "running", "restarting", "paused", "removing":
		l.say(ctx, "an automatic deploy is still running: docker logs %s", p.env.DeployContainer())
		return
	}
	if !l.unlocked(ctx) {
		return
	}
	before, recorded, versions, ok := l.versions(ctx, service)
	if !ok {
		return
	}
	chosen, ok := l.choose(ctx, service, versions)
	if !ok {
		return
	}
	a := l.check(ctx, chosen)
	switch a.kind {
	case enough, noCheck:
	case lacking:
		l.hold(ctx, chosen, a.faults)
		return
	case noAnswer:
		l.noAnswer(ctx, chosen, a)
		return
	}
	// A pull and a check may have taken minutes, and a deploy by a person that
	// began meanwhile is neither to be replaced nor to use the version up. The
	// lock is only read: the deploy started here takes it itself.
	if _, ok := l.free(ctx); !ok || !l.unlocked(ctx) {
		return
	}
	if a.kind == noCheck {
		l.passed += chosen + " has no check of what it needs, and is deployed without one. "
	}
	l.deploy(ctx, chosen, found, before, recorded)
}

// free gives the backend service, and reports false when there is none or
// the environment is held.
func (l *look) free(ctx context.Context) (docker.Service, bool) {
	service, found, err := l.env.BackendService(ctx)
	switch {
	case err != nil:
		l.unreachable(ctx, err)
	case !found:
		l.say(ctx, "not deployed: there is no %s", l.env.Backend())
	case held(service):
		reason := service.Labels[environment.HeldFor]
		if reason == "" {
			reason = l.Name + " was deployed by a person; the deployer's resume lifts the hold"
		}
		l.say(ctx, "held: %s", reason)
	default:
		return service, true
	}
	return docker.Service{}, false
}

func held(service docker.Service) bool {
	return service.Labels[environment.StartedBy] != environment.Automatic
}

func (l *look) unlocked(ctx context.Context) bool {
	taken, err := l.env.Locked(ctx)
	switch {
	case err != nil:
		l.unreachable(ctx, err)
	case taken:
		l.say(ctx, "busy: the lock of %s is taken, by a deploy or a change of its values", l.Name)
	}
	return err == nil && !taken
}

// versions gives the versions to consider, at least one, and the record of
// the last automatic deploy.
func (l *look) versions(ctx context.Context, service docker.Service) (before environment.Deployed, recorded bool, versions []version.Version, ok bool) {
	tags, err := l.Tags(ctx)
	if err != nil {
		// The reason itself may differ each time, by a port say, and would be
		// logged at every look.
		word := "unknown"
		if unread := (*registry.Error)(nil); errors.As(err, &unread) {
			word = unread.Word()
		}
		l.say(ctx, "%s: the registry's list of versions could not be read", word)
		return before, false, nil, false
	}
	accepted := version.Descending(tags, l.Accepts)
	if len(accepted) == 0 {
		l.say(ctx, "no version: the registry holds none that %s accepts (%s)", l.Name, l.Accepts)
		return before, false, nil, false
	}
	before, recorded, err = l.env.LastAutomatic(ctx)
	if err != nil {
		l.unreachable(ctx, err)
		return before, false, nil, false
	}
	if before.Version == accepted[0].String() {
		l.say(ctx, "%s was already started automatically, at %s: a newer version or a deploy by a person follows",
			before.Version, before.At)
		return before, false, nil, false
	}
	running := service.Labels[environment.Version]
	versions = considered(accepted, running, before.Version)
	if len(versions) == 0 {
		above, _ := floor(running, before.Version)
		l.say(ctx, "no version above %s: %s runs %s", above, l.Name, tagOf(imageOf(service)))
		return before, false, nil, false
	}
	return before, recorded, versions, true
}

// imageOf is the image a service runs, without its digest.
func imageOf(service docker.Service) string {
	image, _, _ := strings.Cut(service.Image, "@")
	return image
}

// tagOf is the tag of an image, of a backend the commit it was built from.
func tagOf(image string) string { return image[strings.LastIndex(image, ":")+1:] }

// choose gives the first of versions that may be deployed. No image is
// pulled below it.
func (l *look) choose(ctx context.Context, service docker.Service, versions []version.Version) (chosen string, ok bool) {
	var running *schema.Backend
	// As a deploy judges it: a service that wants no replica runs nothing.
	if service.Replicas == nil || *service.Replicas != 0 {
		image := imageOf(service)
		labels, err := l.env.ImageLabels(ctx, image)
		if err != nil {
			l.say(ctx, "the commit time of %s, which runs now, cannot be read: nothing started: %v", image, err)
			return "", false
		}
		backend, whole := schema.ParseBackend(tagOf(image) + " " + labels[environment.CommitTime])
		if !whole {
			l.say(ctx, "%s, which runs now, carries no commit time: nothing started, and %s waits for a person", image, l.Name)
			return "", false
		}
		running = &backend
	}
	var stored *schema.Record
	record, found, err := l.env.SchemaRecord(ctx, l.RecordLimit)
	if err != nil {
		l.say(ctx, "the schema record of %s cannot be read: nothing started: %v", l.Name, err)
		return "", false
	}
	if found {
		stored = &record
	}

	for _, v := range versions {
		build, ok := l.learn(ctx, v.String())
		if !ok {
			return "", false
		}
		verdict := judge(l.Name, build, running, stored)
		if verdict.Allowed {
			return build.Version, true
		}
		l.passed += fmt.Sprintf("%s is refused: %s. ", build.Version, verdict.Refusal)
	}
	l.say(ctx, "No version may be deployed, and %s waits for a person", l.Name)
	return "", false
}

// learn pulls a version's deployer and reads what its image says, unless an
// earlier look did.
func (l *look) learn(ctx context.Context, name string) (Build, bool) {
	if build, ok := l.learnt[name]; ok {
		return build, true
	}
	image := l.Deployer(name)
	if err := l.env.Pull(ctx, image); err != nil {
		l.say(ctx, "%s could not be pulled: nothing started: %v", image, err)
		return Build{}, false
	}
	labels, err := l.env.ImageLabels(ctx, image)
	if err != nil {
		l.say(ctx, "the labels of %s could not be read: nothing started: %v", image, err)
		return Build{}, false
	}
	record, whole := environment.BuildRecord(labels, name)
	build := Build{Version: name, Record: record, Whole: whole}
	l.learnt[name] = build
	return build, true
}

// answer is what a version's check came to.
type answer struct {
	kind kind
	// faults are what is lacking, and why is why there was no answer.
	faults string
	why    error
}

type kind int

const (
	enough kind = iota
	// noCheck is a version from before the check.
	noCheck
	lacking
	// noAnswer may be a passing fault of Docker's, and the next look asks
	// again.
	noAnswer
)

// The exit codes of a version's check, which are an interface between
// versions.
const (
	exitNoCheck = 2
	exitFaults  = 3
)

func (l *look) check(ctx context.Context, name string) answer {
	ctx, cancel := context.WithTimeoutCause(ctx, l.CheckLimit, fmt.Errorf("it did not end within %s", l.CheckLimit))
	defer cancel()
	output, err := l.env.Check(ctx, l.Deployer(name))
	if err == nil {
		return answer{kind: enough}
	}
	if failed := (*docker.Error)(nil); errors.As(err, &failed) {
		if failed.Code == exitNoCheck {
			return answer{kind: noCheck}
		}
		if faults := needs(output); failed.Code == exitFaults && faults != "" {
			return answer{kind: lacking, faults: faults}
		}
	}
	l.unanswered = true
	// The image may have been removed from the host since it was pulled.
	delete(l.learnt, name)
	return answer{kind: noAnswer, why: err}
}

func (l *look) noAnswer(ctx context.Context, name string, a answer) {
	l.say(ctx, "whether %s has what %s needs could not be checked: nothing started: %v", l.Name, name, a.why)
}

// hold holds the environment for what a version lacks. Once the lock is
// released it says so, since a person who reads it may resume at once, and
// writes the hold for the admin page, which may take a while.
func (l *look) hold(ctx context.Context, name, faults string) {
	faults, ok := l.holdLocked(ctx, name, faults)
	if !ok {
		return
	}
	// The labels are set, so a signal keeps neither the log nor the page from
	// saying so.
	ctx = context.WithoutCancel(ctx)
	// Said even when the hold before it, since lifted, was for the same.
	l.last = ""
	l.say(ctx, "held: %s", heldFor(name, faults))
	if err := l.env.StoreHold(ctx, name, faults); err != nil {
		l.write("the hold is not on the admin page: " + oneLine(err.Error()))
	}
}

// holdLocked takes the lock and asks the check again under it, since a change
// of the stored values takes the lock too. It gives the faults the
// environment is held for.
func (l *look) holdLocked(ctx context.Context, name, faults string) (string, bool) {
	id, err := l.env.TakeLock(ctx, fmt.Sprintf("the poller, to hold %s for %s", l.Name, name))
	if err != nil {
		l.say(ctx, "%s needs: %s. %s could not be held yet: %v", name, faults, l.Name, err)
		return "", false
	}
	defer func() {
		if err := l.env.ReleaseLock(ctx, id); err != nil {
			_, _ = fmt.Fprintln(l.Log, "lock: "+oneLine(err.Error()))
		}
	}()

	service, found, err := l.env.BackendService(ctx)
	switch {
	case err != nil:
		l.unreachable(ctx, err)
		return "", false
	case !found:
		l.say(ctx, "not deployed: there is no %s", l.env.Backend())
		return "", false
	case held(service):
		l.say(ctx, "%s was held by a person while %s was checked: nothing started", l.Name, name)
		return "", false
	}

	switch a := l.check(ctx, name); a.kind {
	case lacking:
		faults = a.faults
	case enough, noCheck:
		l.say(ctx, "what %s needs was stored while it was checked: the next look goes on", name)
		return "", false
	case noAnswer:
		l.noAnswer(ctx, name, a)
		return "", false
	}

	service, found, err = l.env.BackendService(ctx)
	switch {
	case err != nil:
		l.unreachable(ctx, err)
		return "", false
	case !found:
		l.say(ctx, "not deployed: there is no %s", l.env.Backend())
		return "", false
	case !settled(service.UpdateState):
		l.say(ctx, "%s needs: %s. %s could not be held yet: the update of %s is %s",
			name, faults, l.Name, l.env.Backend(), service.UpdateState)
		return "", false
	}
	if err := l.env.Hold(ctx, heldFor(name, faults)); err != nil {
		l.say(ctx, "%s. %s could not be held: %v", heldFor(name, faults), l.Name, err)
		return "", false
	}
	return faults, true
}

func heldFor(name, faults string) string { return name + " needs: " + faults }

// deploy starts the deploy of a version. before is the record it takes the
// place of, when recorded, and old says that the last deploy's container is
// there still.
func (l *look) deploy(ctx context.Context, name string, old bool, before environment.Deployed, recorded bool) {
	container := l.env.DeployContainer()
	if old {
		if err := l.env.RemoveAutomatic(ctx); err != nil {
			l.say(ctx, "the container of the last automatic deploy, %s, could not be removed: nothing started: %v", container, err)
			return
		}
	}
	if err := l.env.CreateAutomatic(ctx, l.Deployer(name), name); err != nil {
		// The image may have been removed from the host since it was pulled.
		delete(l.learnt, name)
		l.say(ctx, "the container for a deploy of %s could not be created: nothing started: %v", name, err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	// The record and the start go together: a signal between them would use
	// the version up with nothing started.
	ctx = context.WithoutCancel(ctx)
	was := "there was none before"
	if recorded {
		was = "the one before named " + before.Version
	}

	if err := l.env.RecordAutomatic(ctx, name, time.Now()); err != nil {
		// One left behind is removed by the next look.
		_ = l.env.RemoveAutomatic(ctx)
		if errors.Is(err, environment.ErrRecordUnknown) {
			l.say(ctx, "%s could not be recorded as started automatically: nothing started, and the record could not be put right (%s): %v",
				name, was, err)
			return
		}
		l.say(ctx, "%s could not be recorded as started automatically: nothing started: %v", name, err)
		return
	}
	err := l.env.StartAutomatic(ctx)
	if err == nil {
		l.say(ctx, "starting a deploy of %s: docker logs %s", name, container)
		return
	}

	// A container still created never ran, a fault of Docker's and not of the
	// version. One in any other state, or whose state is not known, may have
	// started after all, and is left with its record, so that a deploy is
	// never stopped or run twice.
	state := "not known"
	if c, found, stateErr := l.env.AutomaticContainer(ctx); stateErr == nil && found {
		state = c.Status
	}
	if state != "created" {
		l.say(ctx, "starting the container for a deploy of %s failed, and its state is %s: %s is not tried again: %v",
			name, state, name, err)
		return
	}
	if restoreErr := l.env.RestoreAutomatic(ctx, before, recorded); restoreErr != nil {
		l.say(ctx, "the container for a deploy of %s could not be started, and the record could not be put right (%s): %s is not tried again while the record names it: %v",
			name, was, name, errors.Join(err, restoreErr))
		return
	}
	_ = l.env.RemoveAutomatic(ctx)
	l.say(ctx, "the container for a deploy of %s could not be started: the next look tries again: %v", name, err)
}

func (l *look) unreachable(ctx context.Context, err error) {
	l.say(ctx, "Docker cannot be asked about %s: nothing started: %v", l.Name, err)
}

// say logs a message, after what the look passed over, unless it is the one
// logged last. Once ctx has ended, what failed did so for that, and is not
// said.
func (l *look) say(ctx context.Context, format string, args ...any) {
	if ctx.Err() != nil {
		return
	}
	message := oneLine(l.passed + fmt.Sprintf(format, args...))
	if message == l.last {
		return
	}
	l.last = message
	l.write(message)
}

// write logs a line. That it cannot be written changes nothing of the look.
func (p *Poller) write(message string) {
	_, _ = fmt.Fprintf(p.Log, "%s poll: %s\n", time.Now().Format(time.TimeOnly), message)
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
