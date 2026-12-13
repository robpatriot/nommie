// Command simulator plays games between AI players in memory and reports how
// they ended. It needs no database and no server.
//
//	simulator -games 240 rule random random random > run.jsonl
//
// The record of the run goes to standard output: a header line, then a line
// for each game. A report for a person goes to standard error, so that
// redirecting the output keeps the record and still shows the report.
//
//	simulator control -runs 100 a=rule b=rule rule rule
//
// A control check plays many runs and writes no record: where the margins
// of error of each pair fell goes to standard output.
//
//	simulator compare baseline.jsonl candidate.jsonl
//
// A comparison reads two kept records of the same games with one player
// changed, pairs them game by game and writes the difference the change
// made to standard output.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

func main() {
	// An interrupt stops the run from beginning more games. The games in
	// play are finished and every game begun is written before the program
	// exits.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, build()); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "simulator:", err)
		}
		os.Exit(1)
	}
}

// seedLimit bounds a seed that is drawn. Many tools that read JSON hold a
// number exactly only below 2^53, and a seed read back wrongly would repeat a
// different run without any error.
const seedLimit = 1 << 53

func run(ctx context.Context, args []string, stdout, stderr io.Writer, build simulator.Build) error {
	if len(args) > 0 && args[0] == "control" {
		return control(ctx, args[1:], stdout, stderr, build)
	}
	if len(args) > 0 && args[0] == "compare" {
		return compare(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("simulator", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: simulator [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "       simulator control [-runs R] [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "       "+compareUsage)
		_, _ = fmt.Fprintln(stderr, playerUsage)
		flags.PrintDefaults()
	}
	options := runFlags(flags)
	players, err := options.parse(flags, args)
	if err != nil {
		return err
	}
	header, err := simulator.NewHeader(build, players, options.seed, options.games)
	if err != nil {
		return err
	}

	out := bufio.NewWriter(stdout)
	started := time.Now()
	report, timing, runErr := simulator.Run(ctx, header, out, options.workers)
	// The games played before a failure are still written: a record cut
	// short says how far the run got.
	if err := out.Flush(); err != nil {
		return errors.Join(runErr, fmt.Errorf("writing record: %w", err))
	}
	if runErr != nil {
		return runErr
	}
	elapsed := time.Since(started)

	if err := warnIfModified(stderr, header.Build); err != nil {
		return err
	}
	if err := report.Print(stderr); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stderr); err != nil {
		return err
	}
	if err := timing.Print(stderr); err != nil {
		return err
	}
	// Run uses no more workers than there are games.
	used := min(options.workers, header.Games)
	noun := "workers"
	if used == 1 {
		noun = "worker"
	}
	_, err = fmt.Fprintf(stderr, "seed %d; %d seatings in turn; %d %s; %s, %.1f ms a game\n", header.Seed, header.Cycle(),
		used, noun, elapsed.Round(time.Millisecond), float64(elapsed.Milliseconds())/float64(header.Games))
	return err
}

// control plays many runs of the same players and reports where the
// intervals of each pair fell. It writes no record, so its result goes to
// standard output.
func control(ctx context.Context, args []string, stdout, stderr io.Writer, build simulator.Build) error {
	flags := flag.NewFlagSet("simulator control", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: simulator control [-runs R] [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "Plays R runs of the players and counts, for each pair, the runs whose interval lay above zero, contained it or lay below.")
		_, _ = fmt.Fprintln(stderr, playerUsage)
		flags.PrintDefaults()
	}
	runs := flags.Int("runs", 100, "runs to play, each with a seed of its own drawn from the seed")
	options := runFlags(flags)
	players, err := options.parse(flags, args)
	if err != nil {
		return err
	}
	if *runs < 1 {
		return fmt.Errorf("-runs %d: a control check needs at least one run", *runs)
	}
	if err := warnIfModified(stderr, build); err != nil {
		return err
	}
	result, err := simulator.Control(ctx, build, players, options.seed, *runs, options.games, options.workers)
	if err != nil {
		return err
	}
	return result.Print(stdout)
}

const compareUsage = "simulator compare FIRST SECOND"

// compare reads two kept records game by game and writes how the one player
// that differs between them changed the results, the second run less the
// first. It plays no game, so the program's own build plays no part.
func compare(args []string, stdout, stderr io.Writer) error {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(stderr, "usage: "+compareUsage)
		_, _ = fmt.Fprintln(stderr, "Pairs two records of the same games with one player changed, the first being the baseline, and reports the second less the first.")
		return errors.New("name two records")
	}
	firstPath, secondPath := args[0], args[1]
	firstFile, err := os.Open(firstPath)
	if err != nil {
		return err
	}
	defer func() { _ = firstFile.Close() }()
	secondFile, err := os.Open(secondPath)
	if err != nil {
		return err
	}
	defer func() { _ = secondFile.Close() }()

	first, err := simulator.OpenRecord(bufio.NewReader(firstFile))
	if err != nil {
		return fmt.Errorf("%s: %w", firstPath, err)
	}
	second, err := simulator.OpenRecord(bufio.NewReader(secondFile))
	if err != nil {
		return fmt.Errorf("%s: %w", secondPath, err)
	}
	comparison, err := simulator.NewComparison(first.Header(), second.Header())
	if err != nil {
		return err
	}
	// The records are read in step, a game of each at a time. Both headers
	// count the same games, and a reader returns io.EOF only after the last
	// of them, so the two end together.
	for {
		firstGame, firstErr := first.Next()
		if firstErr != nil && !errors.Is(firstErr, io.EOF) {
			return fmt.Errorf("%s: %w", firstPath, firstErr)
		}
		secondGame, secondErr := second.Next()
		if secondErr != nil && !errors.Is(secondErr, io.EOF) {
			return fmt.Errorf("%s: %w", secondPath, secondErr)
		}
		if firstErr != nil && secondErr != nil {
			break
		}
		if firstErr != nil || secondErr != nil {
			return errors.New("one record ended before the other")
		}
		if err := comparison.Add(firstGame, secondGame); err != nil {
			return err
		}
	}
	return comparison.Print(stdout)
}

const playerUsage = "A player is random, rule, or rule with settings: rule:ReadBids=false,RuffVoid=0.5.\n" +
	"A label before it, as in a=rule, makes it a different player from the same one under another label."

// options are the flags a run and a control check share.
type options struct {
	games   int
	seed    uint64
	workers int
}

// runFlags defines the flags a run and a control check share. They are read
// by parse.
func runFlags(flags *flag.FlagSet) *options {
	o := &options{}
	flags.IntVar(&o.games, "games", 240, "games to play, rounded up to a whole number of seating cycles")
	flags.Uint64Var(&o.seed, "seed", 0, "the run's seed: the same seed and players give the same games (default: drawn at random)")
	// GOMAXPROCS is the number of cores the process may use, which inside a
	// container with a processor limit is lower than the machine's count.
	flags.IntVar(&o.workers, "workers", runtime.GOMAXPROCS(0), "games played at once; the result is the same for any number")
	return o
}

// parse reads the flags and the four players, and draws a seed if none was
// given.
func (o *options) parse(flags *flag.FlagSet, args []string) ([engine.Seats]simulator.Player, error) {
	var players [engine.Seats]simulator.Player
	if err := flags.Parse(args); err != nil {
		return players, err
	}
	if o.workers < 1 {
		return players, fmt.Errorf("-workers %d: a run needs at least one worker", o.workers)
	}

	// A seed that was not given is drawn here, once. It is printed, so the
	// run can still be repeated.
	seedGiven := false
	flags.Visit(func(f *flag.Flag) { seedGiven = seedGiven || f.Name == "seed" })
	if !seedGiven {
		drawn, err := rand.Int(rand.Reader, big.NewInt(seedLimit))
		if err != nil {
			return players, fmt.Errorf("drawing a seed: %w", err)
		}
		o.seed = drawn.Uint64()
	}

	if flags.NArg() != engine.Seats {
		flags.Usage()
		return players, errors.New("name four players")
	}
	for i, spec := range flags.Args() {
		player, err := simulator.ParsePlayer(spec)
		if err != nil {
			return players, err
		}
		players[i] = player
	}
	return players, nil
}

// warnIfModified warns that a program built from code that matches no
// commit gives results that cannot be tied to a version.
func warnIfModified(w io.Writer, build simulator.Build) error {
	if !build.Modified {
		return nil
	}
	_, err := fmt.Fprintln(w, "Built from code that matches no commit: this run cannot be tied to a version.")
	return err
}

// build reads what the Go tool recorded in the program when it was built.
func build() simulator.Build {
	info, _ := debug.ReadBuildInfo()
	var settings []debug.BuildSetting
	if info != nil {
		settings = info.Settings
	}
	return buildFrom(runtime.Version(), runtime.GOARCH, settings)
}

// buildFrom makes a Build of the settings the Go tool recorded. The commit
// is recorded by `go build` in a checkout and not by `go run`; a program
// without it is treated as built from modified code.
func buildFrom(version, arch string, settings []debug.BuildSetting) simulator.Build {
	b := simulator.Build{Go: version, Arch: arch, Modified: true}
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			b.Commit = setting.Value
		case "vcs.modified":
			b.Modified = setting.Value != "false"
		// The level of the processor's instruction set changes which
		// floating-point instructions the compiler may use.
		case "GOAMD64", "GOARM64", "GOARM":
			b.Arch = arch + "/" + setting.Value
		}
	}
	if b.Commit == "" {
		b.Modified = true
	}
	return b
}
