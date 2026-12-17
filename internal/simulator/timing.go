package simulator

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/robpatriot/nommie/internal/engine"
)

// Timing is how long each different player took over its decisions in a
// run. It is read from the clock, so two runs of one header give different
// timings; it is kept apart from the report, which they must not.
type Timing struct {
	// Players is in the order of the report's standings.
	Players []PlayerTiming
}

// PlayerTiming is the time one player spent deciding. A decision is one
// turn: the time from asking for a move to having it applied. It is wall
// time, so it grows with the games played at once: judge a limit on a run of
// one worker.
type PlayerTiming struct {
	Player    Player
	Decisions int
	Total     time.Duration
	Longest   time.Duration
}

// spent is the time one seat took over its decisions in one game.
type spent struct {
	decisions int
	total     time.Duration
	longest   time.Duration
}

func (s *spent) add(d time.Duration) {
	s.decisions++
	s.total += d
	s.longest = max(s.longest, d)
}

func newTiming(h Header) Timing {
	different, _ := distinct(h.Players)
	t := Timing{Players: make([]PlayerTiming, len(different))}
	for i, player := range different {
		t.Players[i].Player = player
	}
	return t
}

// add credits the time each seat of a game spent to the player that held
// it.
func (t *Timing) add(seating arrangement, times [engine.Seats]spent) {
	for seat, player := range seating {
		p := &t.Players[player]
		p.Decisions += times[seat].decisions
		p.Total += times[seat].total
		p.Longest = max(p.Longest, times[seat].longest)
	}
}

// Print writes the decision times as a table for a person to read.
func (t Timing) Print(w io.Writer) error {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintln(table, "player\tdecisions\tmean time\tlongest\t")
	for _, p := range t.Players {
		var mean time.Duration
		if p.Decisions > 0 {
			mean = p.Total / time.Duration(p.Decisions)
		}
		_, _ = fmt.Fprintf(table, "%s\t%d\t%s\t%s\t\n", p.Player.Name, p.Decisions, readable(mean), readable(p.Longest))
	}
	return table.Flush()
}

// readable rounds a duration to three or four significant figures, which is
// as far as one run's timing is worth reading.
func readable(d time.Duration) time.Duration {
	switch {
	case d >= time.Second:
		return d.Round(time.Millisecond)
	case d >= time.Millisecond:
		return d.Round(time.Microsecond)
	case d >= time.Microsecond:
		return d.Round(10 * time.Nanosecond)
	}
	return d
}
