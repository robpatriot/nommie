package simulator

import (
	"fmt"
	"io"
	"text/tabwriter"
)

// Summary is the totals of a run for each distinct player. A player in
// several seats of a game is counted once for each.
type Summary struct {
	Games     int
	Standings []Standing
}

// Standing is the totals of one distinct player.
type Standing struct {
	Player Player
	// Seats is how many seats the player held over the run.
	Seats int
	Score int
	// Wins counts a game won outright as one and a game won jointly as an
	// equal share for each winner.
	Wins   float64
	Faults int
}

func newSummary(h Header) Summary {
	different, _ := distinct(h.Players)
	standings := make([]Standing, len(different))
	for i, player := range different {
		standings[i].Player = player
	}
	return Summary{Standings: standings}
}

func (s *Summary) add(seating arrangement, game Game) {
	s.Games++
	for seat, player := range seating {
		standing := &s.Standings[player]
		standing.Seats++
		standing.Score += game.Scores[seat]
		if game.Faults != nil {
			standing.Faults += game.Faults[seat]
		}
	}
	for _, seat := range game.Winners {
		s.Standings[seating[seat]].Wins += 1 / float64(len(game.Winners))
	}
}

// Print writes the summary as a table for a person to read.
func (s Summary) Print(w io.Writer) error {
	// The table holds its rows until Flush, which reports any failure to
	// write them.
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintf(table, "%d games\n", s.Games)
	_, _ = fmt.Fprintln(table, "player\tseats\tmean score\twins\tfaults\t")
	faults := false
	for _, standing := range s.Standings {
		seats := float64(standing.Seats)
		_, _ = fmt.Fprintf(table, "%s\t%d\t%.2f\t%.1f%%\t%d\t\n", standing.Player.Name, standing.Seats,
			float64(standing.Score)/seats, 100*standing.Wins/seats, standing.Faults)
		faults = faults || standing.Faults > 0
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if faults {
		_, err := fmt.Fprintln(w, "A player made faulty moves: this run is not valid for comparison.")
		return err
	}
	return nil
}
