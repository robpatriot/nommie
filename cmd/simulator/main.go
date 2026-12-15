// Command simulator plays games between AI players in memory and reports how
// they ended. It needs no database and no server.
//
//	simulator -games 240 -o ../runs/run.jsonl reckoner random random random
//
// A run's report goes to standard output: the standings, the differences
// between each pair of players, a table of each player's bids against the
// tricks it then won, and the time its decisions took. The record of the
// run, a header line and then a line for each game, is written only to the
// file named by -o. How each player did beside each other is printed only
// with -neighbours.
//
//	simulator bids -by hand,chose -player a=reckoner ../runs/run.jsonl
//
// The bids command plays a kept record's games again, checking each against
// the record, and prints the bids against the tricks cut as asked.
//
//	simulator worth -hands 10-13 -by chose,suit,rank -player a=reckoner ../runs/run.jsonl
//
// The worth command plays a kept record's games again in the same way and
// sets the chance each Reckoner gave a card at the deal of winning a trick
// against how often the card then won one, cut by hand size, by whether the
// seat chose trump and by kind of card.
//
//	simulator control -runs 100 a=reckoner b=reckoner reckoner reckoner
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
	"bytes"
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
	"strconv"
	"strings"
	"time"

	"github.com/robpatriot/nommie/internal/ai"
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
	if len(args) > 0 && args[0] == "bids" {
		return bids(ctx, args[1:], stdout, stderr, build)
	}
	if len(args) > 0 && args[0] == "worth" {
		return worth(ctx, args[1:], stdout, stderr, build)
	}
	flags := flag.NewFlagSet("simulator", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: simulator [-o FILE] [-neighbours] [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "       simulator control [-runs R] [-games N] [-seed S] [-workers W] PLAYER PLAYER PLAYER PLAYER")
		_, _ = fmt.Fprintln(stderr, "       "+compareUsage)
		_, _ = fmt.Fprintln(stderr, "       "+bidsUsage)
		_, _ = fmt.Fprintln(stderr, "       "+worthUsage)
		_, _ = fmt.Fprintln(stderr, playerUsage())
		flags.PrintDefaults()
	}
	path := flags.String("o", "", "the file to write the run's record to; without it no record is kept")
	neighbours := flags.Bool("neighbours", false, "print how each player did beside each other")
	options := runFlags(flags)
	players, err := options.parse(flags, args)
	if err != nil {
		return err
	}
	header, err := simulator.NewHeader(build, players, options.seed, options.games)
	if err != nil {
		return err
	}

	report, bids, timing, elapsed, err := play(ctx, header, *path, options.workers)
	if err != nil {
		return err
	}

	if err := warnIfModified(stdout, header.Build); err != nil {
		return err
	}
	if err := report.Print(stdout); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout); err != nil {
		return err
	}
	if *neighbours && len(report.Pairs) > 0 {
		if err := report.PrintNeighbours(stdout); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(stdout); err != nil {
			return err
		}
	}
	if err := bids.Print(stdout, simulator.BidPrint{}); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout); err != nil {
		return err
	}
	if err := timing.Print(stdout); err != nil {
		return err
	}
	// Run uses no more workers than there are games.
	used := min(options.workers, header.Games)
	noun := "workers"
	if used == 1 {
		noun = "worker"
	}
	_, err = fmt.Fprintf(stdout, "seed %d; %d seatings in turn; %d %s; %s, %.1f ms a game\n", header.Seed, header.Cycle(),
		used, noun, elapsed.Round(time.Millisecond), float64(elapsed.Milliseconds())/float64(header.Games))
	return err
}

// play plays the run, writing its record to the file at path, or to nowhere
// when path is empty, and returns how long the games took.
func play(ctx context.Context, header simulator.Header, path string, workers int) (simulator.Report, simulator.BidTable, simulator.Timing, time.Duration, error) {
	record := io.Discard
	var file *os.File
	if path != "" {
		var err error
		if file, err = os.Create(path); err != nil {
			return simulator.Report{}, simulator.BidTable{}, simulator.Timing{}, 0, err
		}
		record = file
	}
	out := bufio.NewWriter(record)
	started := time.Now()
	report, bids, timing, runErr := simulator.Run(ctx, header, out, workers)
	elapsed := time.Since(started)
	// The games played before a failure are still written: a record cut
	// short says how far the run got.
	err := out.Flush()
	if file != nil {
		err = errors.Join(err, file.Close())
	}
	if err != nil {
		return simulator.Report{}, simulator.BidTable{}, simulator.Timing{}, 0, errors.Join(runErr, fmt.Errorf("writing record: %w", err))
	}
	if runErr != nil {
		return simulator.Report{}, simulator.BidTable{}, simulator.Timing{}, 0, runErr
	}
	return report, bids, timing, elapsed, nil
}

const bidsUsage = "simulator bids [-by CUTS] [-player NAME] [-each-bid] [-workers W] RECORD"

// bids plays a kept record's games again and writes each player's bids
// against the tricks it then won. Nothing is written to standard output
// unless the whole table can be.
func bids(ctx context.Context, args []string, stdout, stderr io.Writer, build simulator.Build) error {
	flags := flag.NewFlagSet("simulator bids", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: "+bidsUsage)
		_, _ = fmt.Fprintln(stderr, "Plays a record's games again, checking each against the record, and counts each player's bids against the tricks it then won.")
		flags.PrintDefaults()
	}
	by := flags.String("by", "", "cut each player's bids by any of hand, position, chose and trump, joined by commas")
	player := flags.String("player", "", "show only the player named so, as it was named for the run")
	eachBid := flags.Bool("each-bid", false, "show a row for each bid made as well as one for all of them")
	workers := flags.Int("workers", runtime.GOMAXPROCS(0), "games played at once; the result is the same for any number")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return errors.New("name one record")
	}
	if *workers < 1 {
		return fmt.Errorf("-workers %d: a replay needs at least one worker", *workers)
	}
	cuts, err := simulator.ParseBidCuts(*by)
	if err != nil {
		return fmt.Errorf("-by: %w", err)
	}
	options := simulator.BidPrint{Cuts: cuts, Player: *player, EachBid: *eachBid}

	path := flags.Arg(0)
	record, closeRecord, err := openRecord(path)
	if err != nil {
		return err
	}
	defer closeRecord()
	header := record.Header()
	// A player that is not in the run is refused before the games are
	// played again, from an empty table of the same players.
	empty, err := simulator.NewBidTable(header, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := empty.Print(io.Discard, options); err != nil {
		return fmt.Errorf("-player: %w", err)
	}
	report, table, err := simulator.Replay(ctx, build, record, *workers)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeReplayed(stdout, header, build, report, func(w io.Writer) error { return table.Print(w, options) })
}

// openRecord opens the record at path and reads its header. The function
// returned closes the file.
func openRecord(path string) (*simulator.RecordReader, func(), error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	record, err := simulator.OpenRecord(bufio.NewReader(file))
	if err != nil {
		_ = file.Close()
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return record, func() { _ = file.Close() }, nil
}

// writeReplayed writes what a command that replays a record prints: the
// line that marks a modified build, the record's or the program's, then the
// games and the seed, then the table, then the line that marks a run with
// faulty moves. Nothing is written unless all of it can be.
func writeReplayed(stdout io.Writer, header simulator.Header, build simulator.Build, report simulator.Report, table func(io.Writer) error) error {
	var out bytes.Buffer
	modified := simulator.Build{Modified: header.Build.Modified || build.Modified}
	if err := warnIfModified(&out, modified); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(&out, "%d games; seed %d\n", report.Games, header.Seed)
	if err := table(&out); err != nil {
		return err
	}
	for _, standing := range report.Standings {
		if standing.Faults > 0 {
			_, _ = fmt.Fprintln(&out, simulator.FaultyRun)
			break
		}
	}
	_, err := out.WriteTo(stdout)
	return err
}

const worthUsage = "simulator worth [-by CUTS] [-player NAME] [-hands MIN-MAX] [-workers W] RECORD"

// worth plays a kept record's games again and writes the chance each
// Reckoner gave a card at the deal against how often the card won a trick.
// Nothing is written to standard output unless the whole table can be.
func worth(ctx context.Context, args []string, stdout, stderr io.Writer, build simulator.Build) error {
	flags := flag.NewFlagSet("simulator worth", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: "+worthUsage)
		_, _ = fmt.Fprintln(stderr, "Plays a record's games again, checking each against the record, and sets the chance each Reckoner gave a card at the deal against how often it won a trick.")
		flags.PrintDefaults()
	}
	by := flags.String("by", "", "cut each player's cards by any of hand, chose, suit, rank and length, joined by commas")
	player := flags.String("player", "", "show only the player named so, as it was named for the run")
	hands := flags.String("hands", "", "keep only the hand sizes from MIN to MAX, as in 10-13")
	workers := flags.Int("workers", runtime.GOMAXPROCS(0), "games played at once; the result is the same for any number")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return errors.New("name one record")
	}
	if *workers < 1 {
		return fmt.Errorf("-workers %d: a replay needs at least one worker", *workers)
	}
	cuts, err := simulator.ParseWorthCuts(*by)
	if err != nil {
		return fmt.Errorf("-by: %w", err)
	}
	options := simulator.WorthPrint{Cuts: cuts, Player: *player}
	handsGiven := false
	flags.Visit(func(f *flag.Flag) { handsGiven = handsGiven || f.Name == "hands" })
	if handsGiven {
		if options.MinHand, options.MaxHand, err = parseHands(*hands); err != nil {
			return fmt.Errorf("-hands: %w", err)
		}
	}

	path := flags.Arg(0)
	record, closeRecord, err := openRecord(path)
	if err != nil {
		return err
	}
	defer closeRecord()
	header := record.Header()
	// What the header alone shows to be wrong is refused before the games
	// are played again, from an empty table of the same players.
	empty, err := simulator.NewWorthTable(header, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := empty.Print(io.Discard, options); err != nil {
		return fmt.Errorf("-player: %w", err)
	}
	reckoners := 0
	for _, p := range empty.Players {
		if p.Kind == simulator.KindReckoner {
			reckoners++
		}
		if p.Name == *player && p.Kind != simulator.KindReckoner {
			return fmt.Errorf("-player: %q is a %s player, which gives no chances", *player, p.Kind)
		}
	}
	if reckoners == 0 {
		return fmt.Errorf("%s: no player of the record is a Reckoner", path)
	}
	report, table, err := simulator.ReplayWorth(ctx, build, record, *workers)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeReplayed(stdout, header, build, report, func(w io.Writer) error { return table.Print(w, options) })
}

// The smallest and largest hands a round deals.
const smallestHand, largestHand = 2, engine.DeckSize / engine.Seats

// parseHands reads a range of hand sizes such as "10-13".
func parseHands(s string) (int, int, error) {
	low, high, ok := strings.Cut(s, "-")
	if !ok {
		return 0, 0, fmt.Errorf("%q is not MIN-MAX", s)
	}
	// Atoi alone would also take a sign.
	digits := func(part string) bool {
		return part != "" && strings.Trim(part, "0123456789") == ""
	}
	if !digits(low) || !digits(high) {
		return 0, 0, fmt.Errorf("%q is not MIN-MAX", s)
	}
	minHand, err := strconv.Atoi(low)
	if err != nil {
		return 0, 0, fmt.Errorf("%q is not MIN-MAX", s)
	}
	maxHand, err := strconv.Atoi(high)
	if err != nil {
		return 0, 0, fmt.Errorf("%q is not MIN-MAX", s)
	}
	if minHand < smallestHand || maxHand > largestHand || minHand > maxHand {
		return 0, 0, fmt.Errorf("%q: hand sizes run from %d to %d, the first no greater than the second", s, smallestHand, largestHand)
	}
	return minHand, maxHand, nil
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
		_, _ = fmt.Fprintln(stderr, playerUsage())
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

// playerUsage lists the kinds of player, which are the AI package's
// personalities.
func playerUsage() string {
	return "A player is one of " + strings.Join(ai.Personalities(), ", ") +
		", or reckoner with settings: reckoner:SideLength=0.6,RuffVoid=0.5.\n" +
		"A label before it, as in a=reckoner, makes it a different player from the same one under another label."
}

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
