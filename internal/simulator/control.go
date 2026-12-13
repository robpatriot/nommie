package simulator

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/robpatriot/nommie/internal/engine"
)

// ControlResult is where the intervals of many runs of the same players
// fell. Run with one player under two labels, the intervals of that pair
// should contain zero in about 95 runs of 100; run with a strong player and
// a weak one, they should lie on one side of zero every time. The result
// gives no verdict, since it cannot know which the players named are meant
// to be.
type ControlResult struct {
	// Players are the different players, in the order first named.
	Players []Player
	Seed    uint64
	Runs    int
	// Games is the games in each run, rounded up to a whole number of
	// seating cycles.
	Games int
	Pairs []ControlPair
	// Faults is the faulty moves made over all the runs.
	Faults int
}

// ControlPair counts where the interval of a pair of players, as indexes
// into Players, fell in each run.
type ControlPair struct {
	First, Second int
	Score, Wins   Spread
}

// Spread counts runs by where an interval, the mean plus or minus its
// margin, lay: wholly above zero, containing zero, or wholly below.
type Spread struct {
	Above, Zero, Below int
}

func (s *Spread) add(sample Sample) {
	mean := sample.Mean()
	// A sample with no margin says nothing, so it is counted as containing
	// zero. A run of two different players has at least four games, so it
	// does not happen.
	m, ok := sample.Margin()
	switch {
	case !ok:
		s.Zero++
	case mean-m > 0:
		s.Above++
	case mean+m < 0:
		s.Below++
	default:
		s.Zero++
	}
}

// Control plays the given number of runs of the players, each of the given
// games on all the workers, and counts where each pair's intervals fell. No
// record is kept. Each run has a seed of its own drawn from the seed given,
// so the same arguments give the same result.
func Control(ctx context.Context, build Build, players [engine.Seats]Player, seed uint64, runs, games, workers int) (ControlResult, error) {
	if runs < 1 {
		return ControlResult{}, fmt.Errorf("a control check needs at least one run, not %d", runs)
	}
	different, _ := distinct(players)
	if len(different) < 2 {
		return ControlResult{}, errors.New("the four players are one player, so there is no pair to compare")
	}
	result := ControlResult{Players: different, Seed: seed, Runs: runs}
	for r := range runs {
		h, err := NewHeader(build, players, controlSeed(seed, r), games)
		if err != nil {
			return ControlResult{}, err
		}
		report, _, _, err := Run(ctx, h, io.Discard, workers)
		if err != nil {
			return ControlResult{}, fmt.Errorf("run %d of %d: %w", r+1, runs, err)
		}
		result.Games = h.Games
		if result.Pairs == nil {
			result.Pairs = make([]ControlPair, len(report.Pairs))
			for i, pair := range report.Pairs {
				result.Pairs[i] = ControlPair{First: pair.First, Second: pair.Second}
			}
		}
		for i, pair := range report.Pairs {
			result.Pairs[i].Score.add(pair.Score)
			result.Pairs[i].Wins.add(pair.Wins)
		}
		for _, standing := range report.Standings {
			result.Faults += standing.Faults
		}
	}
	return result, nil
}

// controlSeed returns the seed of one run of a control check.
func controlSeed(seed uint64, run int) uint64 {
	h := sha256.New()
	h.Write([]byte("nommie/simulator/control/v1"))
	var numbers [16]byte
	binary.BigEndian.PutUint64(numbers[:8], seed)
	binary.BigEndian.PutUint64(numbers[8:], uint64(run))
	h.Write(numbers[:])
	return binary.BigEndian.Uint64(h.Sum(nil))
}

// Print writes the result as a table for a person to read.
func (c ControlResult) Print(w io.Writer) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprint(table, "players:")
	for _, player := range c.Players {
		_, _ = fmt.Fprintf(table, " %s", player.Name)
	}
	_, _ = fmt.Fprintf(table, "\n%d runs of %d games; seed %d\n", c.Runs, c.Games, c.Seed)
	_, _ = fmt.Fprintln(table, "Runs whose 95% interval of the difference, first less second, lay above zero, contained it or lay below.")
	_, _ = fmt.Fprintln(table, "first\tsecond\tscore above\tzero\tbelow\twins above\tzero\tbelow\t")
	for _, pair := range c.Pairs {
		_, _ = fmt.Fprintf(table, "%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t\n",
			c.Players[pair.First].Name, c.Players[pair.Second].Name,
			pair.Score.Above, pair.Score.Zero, pair.Score.Below,
			pair.Wins.Above, pair.Wins.Zero, pair.Wins.Below)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Players that are the same are expected to contain zero in about 95 runs of 100."); err != nil {
		return err
	}
	if c.Faults > 0 {
		_, err := fmt.Fprintln(w, "A player made faulty moves: these runs are not valid for comparison.")
		return err
	}
	return nil
}
