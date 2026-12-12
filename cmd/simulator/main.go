// Command simulator plays games between AI players in memory and reports how
// they ended. It needs no database and no server.
//
//	simulator -games 240 rule random random random > run.jsonl
//
// The record of the run goes to standard output: a header line, then a line
// for each game. A summary for a person goes to standard error, so that
// redirecting the output keeps the record and still shows the summary.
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
	flags := flag.NewFlagSet("simulator", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: simulator [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "A player is random, rule, or rule with settings: rule:ReadBids=false,RuffVoid=0.5")
		flags.PrintDefaults()
	}
	games := flags.Int("games", 240, "games to play, rounded up to a whole number of seating cycles")
	seed := flags.Uint64("seed", 0, "the run's seed: the same seed and players give the same games (default: drawn at random)")
	// GOMAXPROCS is the number of cores the process may use, which inside a
	// container with a processor limit is lower than the machine's count.
	workers := flags.Int("workers", runtime.GOMAXPROCS(0), "games played at once; the record is the same for any number")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *workers < 1 {
		return fmt.Errorf("-workers %d: a run needs at least one worker", *workers)
	}

	// A seed that was not given is drawn here, once, outside the run. The
	// header records it, so the run can still be repeated.
	seedGiven := false
	flags.Visit(func(f *flag.Flag) { seedGiven = seedGiven || f.Name == "seed" })
	if !seedGiven {
		drawn, err := rand.Int(rand.Reader, big.NewInt(seedLimit))
		if err != nil {
			return fmt.Errorf("drawing a seed: %w", err)
		}
		*seed = drawn.Uint64()
	}

	if flags.NArg() != engine.Seats {
		flags.Usage()
		return errors.New("name four players")
	}
	var players [engine.Seats]simulator.Player
	for i, spec := range flags.Args() {
		player, err := simulator.ParsePlayer(spec)
		if err != nil {
			return err
		}
		players[i] = player
	}
	header, err := simulator.NewHeader(build, players, *seed, *games)
	if err != nil {
		return err
	}

	out := bufio.NewWriter(stdout)
	started := time.Now()
	summary, runErr := simulator.Run(ctx, header, out, *workers)
	// The games played before a failure are still written: a record cut
	// short says how far the run got.
	if err := out.Flush(); err != nil {
		return errors.Join(runErr, fmt.Errorf("writing record: %w", err))
	}
	if runErr != nil {
		return runErr
	}
	elapsed := time.Since(started)

	if header.Build.Modified {
		if _, err := fmt.Fprintln(stderr, "Built from code that matches no commit: this run cannot be tied to a version."); err != nil {
			return err
		}
	}
	if err := summary.Print(stderr); err != nil {
		return err
	}
	// Run uses no more workers than there are games.
	used := min(*workers, header.Games)
	noun := "workers"
	if used == 1 {
		noun = "worker"
	}
	_, err = fmt.Fprintf(stderr, "seed %d; %d seatings in turn; %d %s; %s, %.1f ms a game\n", header.Seed, header.Cycle(),
		used, noun, elapsed.Round(time.Millisecond), float64(elapsed.Milliseconds())/float64(header.Games))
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
