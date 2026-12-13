package simulator

import (
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
)

// Comparison pairs two runs game by game. Two runs on one seed, with the
// same games and the same players but for one, play the same cards with the
// same seats and opponents, so the difference within each game is the
// effect of the one change. It is built from the two headers, fed the games
// of both in order and printed, as a Report is.
type Comparison struct {
	// Games counts the games of each run added so far.
	Games int
	Seed  uint64
	// Unversioned reports that either run was built from modified code or
	// from an unknown commit.
	Unversioned bool
	// Players holds each different player once: the changed player first,
	// then the others in the order first named.
	Players []Compared

	// cycle is the seatings both runs take in turn, as indexes into the
	// runs' different players, and limit their games.
	cycle []arrangement
	limit int
	// entry gives, for each of the runs' different players, its index in
	// Players.
	entry []int
}

// Compared is one player in both runs, with one number for each game: the
// mean of the seats the player held in that game. The differences are the
// second run less the first.
type Compared struct {
	First, Second           Player
	Changed                 bool
	FirstScore, SecondScore Sample
	// FirstWins and SecondWins are the share of the win of each seat held;
	// a game won by k seats gives each 1/k.
	FirstWins, SecondWins     Sample
	Score, Wins               Sample
	FirstFaults, SecondFaults int
}

// NewComparison returns an empty comparison of two runs, or why they cannot
// be compared. The runs must share seed, games, build and seating pattern,
// and exactly one of their different players may differ in kind or
// settings. A looser match would print a plausible number for runs that are
// not the same games with one thing changed.
func NewComparison(first, second Header) (Comparison, error) {
	if err := first.check(); err != nil {
		return Comparison{}, fmt.Errorf("first run: %w", err)
	}
	if err := second.check(); err != nil {
		return Comparison{}, fmt.Errorf("second run: %w", err)
	}
	switch {
	case first.Seed != second.Seed:
		return Comparison{}, fmt.Errorf("seeds differ: %d and %d", first.Seed, second.Seed)
	case first.Games != second.Games:
		return Comparison{}, fmt.Errorf("numbers of games differ: %d and %d", first.Games, second.Games)
	// A game replays identically only under the same code, Go version and
	// processor type, so a difference could otherwise come from the build.
	case first.Build.Commit != second.Build.Commit:
		return Comparison{}, fmt.Errorf("commits differ: %q and %q", first.Build.Commit, second.Build.Commit)
	case first.Build.Go != second.Build.Go:
		return Comparison{}, fmt.Errorf("the Go versions differ: %s and %s", first.Build.Go, second.Build.Go)
	case first.Build.Arch != second.Build.Arch:
		return Comparison{}, fmt.Errorf("processor types differ: %s and %s", first.Build.Arch, second.Build.Arch)
	}

	// The seatings a run takes follow from which of its four players are
	// the same, so the two runs give each seat to corresponding players only
	// when that pattern is equal. Labels change nothing in play and are not
	// compared.
	firstPlayers, pattern := distinct(first.Players)
	secondPlayers, secondPattern := distinct(second.Players)
	if pattern != secondPattern {
		return Comparison{}, fmt.Errorf("seating patterns differ: %v and %v", pattern, secondPattern)
	}
	changed := -1
	for i := range firstPlayers {
		if firstPlayers[i].plays(secondPlayers[i]) {
			continue
		}
		if changed >= 0 {
			return Comparison{}, fmt.Errorf("more than one player differs: %s and %s",
				firstPlayers[changed].Name, firstPlayers[i].Name)
		}
		changed = i
	}
	if changed < 0 {
		return Comparison{}, errors.New("no player differs between the runs")
	}

	c := Comparison{
		Seed:        first.Seed,
		Unversioned: first.Build.Modified || second.Build.Modified || first.Build.Commit == "",
		cycle:       arrangements(pattern),
		limit:       first.Games,
		entry:       make([]int, len(firstPlayers)),
	}
	order := []int{changed}
	for i := range firstPlayers {
		if i != changed {
			order = append(order, i)
		}
	}
	for at, i := range order {
		c.entry[i] = at
		c.Players = append(c.Players, Compared{First: firstPlayers[i], Second: secondPlayers[i], Changed: i == changed})
	}
	return c, nil
}

// Add adds the next game of each run. Games are added in the order of their
// numbers, from 0. A pair in which either game is not the next, or names
// impossible winners, is refused and changes nothing.
func (c *Comparison) Add(first, second Game) error {
	for _, run := range []struct {
		name string
		game Game
	}{{"first run", first}, {"second run", second}} {
		if err := admit(run.game, c.Games, c.limit); err != nil {
			return fmt.Errorf("%s: %w", run.name, err)
		}
	}
	// Both runs seat the same players in the same seats.
	seating := c.cycle[c.Games%len(c.cycle)]
	firstScore, firstWins := perPlayer(first, seating, len(c.Players))
	secondScore, secondWins := perPlayer(second, seating, len(c.Players))
	for i, at := range c.entry {
		p := &c.Players[at]
		p.FirstScore.Add(firstScore[i])
		p.SecondScore.Add(secondScore[i])
		p.FirstWins.Add(firstWins[i])
		p.SecondWins.Add(secondWins[i])
		p.Score.Add(secondScore[i] - firstScore[i])
		p.Wins.Add(secondWins[i] - firstWins[i])
	}
	for seat, player := range seating {
		p := &c.Players[c.entry[player]]
		if first.Faults != nil {
			p.FirstFaults += first.Faults[seat]
		}
		if second.Faults != nil {
			p.SecondFaults += second.Faults[seat]
		}
	}
	c.Games++
	return nil
}

// Print writes the comparison as a table for a person to read.
func (c Comparison) Print(w io.Writer) error {
	// The lines before the table go through it too, so that a failure to
	// write them is reported by Flush.
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	if c.Unversioned {
		_, _ = fmt.Fprintln(table, "Built from code that matches no commit: these runs cannot be tied to a version.")
	}
	_, _ = fmt.Fprintf(table, "%d games; seed %d\n", c.Games, c.Seed)
	_, _ = fmt.Fprintln(table, "Differences are the second run less the first: a positive one favours the second. Margins are 95%.")
	_, _ = fmt.Fprintln(table, "first\tsecond\tchanged\tscore 1\tscore 2\tdifference\tmargin\tdeviation\twins 1\twins 2\tdifference\tmargin\t")
	faults := false
	for _, p := range c.Players {
		changed := ""
		if p.Changed {
			changed = "*"
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%.2f\t%.2f\t%+.2f\t%s\t%.2f\t%.1f%%\t%.1f%%\t%+.1f%%\t%s\t\n",
			p.First.Name, p.Second.Name, changed,
			p.FirstScore.Mean(), p.SecondScore.Mean(), p.Score.Mean(), margin(p.Score, 1, "%.2f"), p.Score.Deviation(),
			100*p.FirstWins.Mean(), 100*p.SecondWins.Mean(), 100*p.Wins.Mean(), margin(p.Wins, 100, "%.1f%%"))
		faults = faults || p.FirstFaults > 0 || p.SecondFaults > 0
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if faults {
		_, err := fmt.Fprintln(w, "A player made faulty moves: this comparison is not valid.")
		return err
	}
	return nil
}
