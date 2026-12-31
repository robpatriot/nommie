// Package deployer is the deployer's program: the entry point of the deployer's
// image, which holds the deploy/ folder of the commit it was built from and
// deploys that commit's images. It answers the commands that help describes,
// and the questions that the scripts of scripts/ ask of the rules those commands
// use.
//
// It works in the folder deploy/. version, lock, ask-registry and upstream read
// no file there, and are asked from anywhere.
package deployer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robpatriot/nommie/internal/deployer/docker"
	"github.com/robpatriot/nommie/internal/deployer/environment"
	"github.com/robpatriot/nommie/internal/deployer/registry"
	"github.com/robpatriot/nommie/internal/deployer/values"
)

// The exit codes. Those of check are an interface between versions: a poller
// of another version reads them (package poller).
const (
	exitDone   = 0
	exitFailed = 1
	exitUsage  = 2
	exitFaults = 3
)

// command is one command. Its name is one word or two.
type command struct {
	name string
	// params are the arguments as the usage message gives them.
	params   string
	min, max int
	// flags are the flags it takes, which may stand anywhere among the words.
	flags []string
	// ofEnvironment says that the first argument is an environment's name.
	ofEnvironment bool
	// uncut says that the command runs to its end whatever signal comes: the
	// script that asks has the trap, and must learn the answer.
	uncut bool
	// hangup says that a closed terminal ends the command as Ctrl-C does. Any
	// other ends there and then, and what it started in Docker runs on.
	hangup bool
	run    func(ctx context.Context, c *call) error
}

// call is one run of a command: its arguments and what it may use.
type call struct {
	// name begins what the command says on standard error.
	name string
	// args are the words after the command's name, and flags the flags given.
	args   []string
	flags  []string
	docker *docker.Client
	getenv func(string) string
	// environ is what getenv reads.
	environ []string
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
}

// environment is the one that the first argument names.
func (c *call) environment() *environment.Environment {
	return environment.New(c.args[0], c.docker)
}

// isSet says whether a variable is set, to nothing too.
func (c *call) isSet(variable string) bool {
	return slices.ContainsFunc(c.environ, func(entry string) bool { return strings.HasPrefix(entry, variable+"=") })
}

func (c *call) log(format string, args ...any) {
	say(c.stderr, c.name+": "+fmt.Sprintf(format, args...))
}

// say writes a line to standard error. That it cannot be written changes
// nothing of what the command did.
func say(stderr io.Writer, line string) { _, _ = fmt.Fprintln(stderr, line) }

// print writes an answer to standard output, unless a signal has ended the
// command.
func (c *call) print(ctx context.Context, answer string) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	_, err := io.WriteString(c.stdout, answer)
	return err
}

// readAll reads standard input to its end, or until a signal: a terminal
// may never end it.
func (c *call) readAll(ctx context.Context) ([]byte, error) {
	type input struct {
		text []byte
		err  error
	}
	read := make(chan input, 1)
	// A read cannot be cut off. One still waiting ends with the program.
	go func() {
		text, err := io.ReadAll(c.stdin)
		read <- input{text, err}
	}()
	select {
	case in := <-read:
		return in.text, in.err
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// number reads a setting that is a whole number above 0, of at most nine
// digits.
func (c *call) number(variable string, unset int) (int, error) {
	text := c.getenv(variable)
	if text == "" {
		return unset, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || !values.IsShortNumber(text) {
		return 0, &ended{exitUsage, fmt.Sprintf("%s: %s is a whole number above 0, of at most nine digits, not %s", c.name, variable, text)}
	}
	return n, nil
}

// page is how many tags to ask a registry for at a time.
func (c *call) page() (int, error) { return c.number("LIST_TAGS_PAGE", 100) }

func (c *call) credentials() registry.Credentials {
	return registry.Credentials{User: c.getenv("REGISTRY_USER"), Password: c.getenv("REGISTRY_PASSWORD")}
}

// handedOver is the end of a command that another process did the work of. Its
// exit code stands whatever signal came, since the signal was passed on and the
// other answered it. A code of 0 is no failure.
type handedOver struct{ code int }

func (h handedOver) Error() string { return fmt.Sprintf("ended with exit code %d", h.code) }

// ended is an error that gives the exit code, and the message whole.
type ended struct {
	code    int
	message string
}

func (e *ended) Error() string { return e.message }

// signalled is why a context ended when a signal ended it.
type signalled struct{ signal syscall.Signal }

// code is what a process that the signal ended exits with.
func (s signalled) code() int { return 128 + int(s.signal) }

func (s signalled) Error() string { return "stopped by a signal (" + s.signal.String() + ")" }

// Main runs the command that args name, without the program's own name, and
// gives the exit code. It alone reads environ.
func Main(ctx context.Context, args, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// Only the stored values reach a stack: one left out of them must not be
	// taken from the environment the program was started in.
	environ = slices.DeleteFunc(slices.Clone(environ), func(entry string) bool { return strings.HasPrefix(entry, "SITE_") })
	getenv := func(name string) (value string) {
		for _, entry := range environ {
			if v, ok := strings.CutPrefix(entry, name+"="); ok {
				value = v
			}
		}
		return value
	}
	args, forLogs := cutLogs(args)
	words, flags := split(args)
	if slices.Contains(flags, "-h") || slices.Contains(flags, "--help") {
		if _, err := io.WriteString(stdout, help); err != nil {
			return exitFailed
		}
		return exitDone
	}
	cmd, args, err := choose(commands(), append(words, forLogs...), flags)
	if err != nil {
		say(stderr, err.Error())
		return exitUsage
	}
	return run(ctx, cmd, &call{
		name: label(cmd), args: args, flags: flags, docker: docker.New(environ), getenv: getenv, environ: environ,
		stdin: stdin, stdout: stdout, stderr: stderr,
	})
}

// label is the first word of a command's name.
func label(cmd command) string {
	word, _, _ := strings.Cut(cmd.name, " ")
	return word
}

// cutLogs cuts off what follows `monitoring <environment> logs`: that is a
// query and logcli's flags, which are passed on as they are.
func cutLogs(args []string) (before, after []string) {
	var words []string
	for i, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if words = append(words, arg); len(words) == 3 {
			if words[0] == "monitoring" && words[2] == "logs" {
				return args[:i+1], args[i+1:]
			}
			break
		}
	}
	return args, nil
}

// split parts the flags from the other words.
func split(args []string) (words, flags []string) {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
		} else {
			words = append(words, arg)
		}
	}
	return words, flags
}

// choose finds the command that words begin with, and gives the words after
// its name. An error is one of usage.
func choose(commands []command, words, flags []string) (command, []string, error) {
	for _, cmd := range commands {
		name := strings.Split(cmd.name, " ")
		if len(words) < len(name) || strings.Join(words[:len(name)], " ") != cmd.name {
			continue
		}
		rest := words[len(name):]
		for _, flag := range flags {
			if !slices.Contains(cmd.flags, flag) {
				return command{}, nil, fmt.Errorf("deployer: %s takes no flag %s", cmd.name, flag)
			}
		}
		if len(rest) < cmd.min || len(rest) > cmd.max {
			return command{}, nil, fmt.Errorf("usage: deployer %s %s", cmd.name, cmd.params)
		}
		if cmd.ofEnvironment && !environment.ValidName(rest[0]) {
			return command{}, nil, fmt.Errorf("%s: an environment's name is lower-case letters, digits and hyphens", label(cmd))
		}
		return cmd, rest, nil
	}
	if len(words) == 0 {
		return command{}, nil, errors.New(strings.TrimSuffix(help, "\n"))
	}
	return command{}, nil, fmt.Errorf("deployer: unknown command: %s\n%s", words[0], strings.TrimSuffix(help, "\n"))
}

// run runs a command under the rules every one has. A signal ends its
// context, and the exit code is then 128 and the signal's number, whatever
// the command came to.
func run(ctx context.Context, cmd command, c *call) int {
	ctx, cancel := context.WithCancelCause(ctx)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	// Under nohup it is ignored, and stays so.
	if cmd.hangup && !signal.Ignored(syscall.SIGHUP) {
		signal.Notify(signals, syscall.SIGHUP)
	}
	watched := make(chan int)
	go func() {
		code := 0
		// Closed once the command is over, and read to its end, so that a
		// signal that comes at the last moment counts too.
		for s := range signals {
			if s, ok := s.(syscall.Signal); ok && !cmd.uncut && code == 0 {
				code = signalled{s}.code()
				cancel(signalled{s})
			}
		}
		watched <- code
	}()

	err := recovered(func() error { return cmd.run(ctx, c) })
	signal.Stop(signals)
	close(signals)
	stopped := <-watched
	cancel(nil)

	code := exitDone
	var end *ended
	var other handedOver
	switch {
	case err == nil:
	case errors.As(err, &other):
		return other.code
	case errors.As(err, &signalled{}): // Said by the exit code.
	case errors.As(err, &end):
		code = end.code
		if end.message != "" {
			say(c.stderr, end.message)
		}
	default:
		code = exitFailed
		c.log("%v", err)
	}
	if stopped != 0 {
		return stopped
	}
	return code
}

// panicked is a fault in the program.
type panicked struct{ what string }

func (p *panicked) Error() string { return "a fault in the program: " + p.what }

// recovered runs f, and turns a panic into an error. Go ends a
// program that panics with 2, which a poller reads as "this version has no
// check" and answers by deploying without one.
func recovered(f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = &panicked{fmt.Sprintf("%v\n%s", p, debug.Stack())}
		}
	}()
	return f()
}

// withLock runs f while this command holds the environment's lock, recorded
// as what. It releases the lock however f ends.
func withLock(ctx context.Context, c *call, what string, f func(*environment.Environment) error) error {
	env := c.environment()
	id, err := env.TakeLock(ctx, what)
	if err != nil {
		return lockError(err)
	}
	defer releaseLock(ctx, c, env, id)
	return f(env)
}

func releaseLock(ctx context.Context, c *call, env *environment.Environment, id string) {
	if err := env.ReleaseLock(ctx, id); err != nil {
		say(c.stderr, "lock: "+err.Error())
	}
}

func lockError(err error) error {
	if errors.As(err, &signalled{}) {
		return err
	}
	return &ended{exitFailed, "lock: " + err.Error()}
}

// readLines reads the names on standard input, one a line.
func (c *call) readLines(ctx context.Context) ([]string, error) {
	text, err := c.readAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading standard input: %w", err)
	}
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(string(text)))
	scanner.Buffer(nil, len(text)+1)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	return out, scanner.Err()
}

// recordLimit is how long each question for the schema record is given.
const recordLimit = 10 * time.Second
