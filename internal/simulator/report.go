package simulator

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/robpatriot/nommie/internal/engine"
)

// Report is what a run shows of the players: totals for each different
// player, the difference between each pair of them with its margin of
// error, and how each did beside each other. It is a function of the run's
// header and its games, added in order, and of nothing else, so a run read
// back from its record gives the same report.
//
// A player in several seats of a game is counted once for each seat in its
// standing. Pairs and neighbours take one number for each game: the scores
// at one table depend on one another, so the games and not the seats are
// the independent measurements.
type Report struct {
	Games     int
	Standings []Standing
	// Pairs holds each pair of different players once, the first named
	// first: (0,1), (0,2), ... (2,3).
	Pairs []Pair
	// Neighbours is ordered by player, then relation, then the other
	// player, and holds only the combinations that happened.
	Neighbours []Neighbour
	// Seatings counts the games that used each seating of the cycle.
	Seatings []int

	// cycle is the seatings the run takes in turn, and limit its games.
	cycle []arrangement
	limit int
}

// Standing is the totals of one different player.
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

// Pair is the difference between two players, as indexes into Standings,
// the first less the second, with one number for each game: the mean score
// of the first's seats less the second's, and the first's share of the win
// for each seat it held less the second's.
type Pair struct {
	First, Second int
	Score, Wins   Sample
}

// Relation is where one seat sits from another. Seats are numbered
// clockwise and the seat to a player's left is the next one.
type Relation int

// The relations, in the order they are reported.
const (
	Left Relation = iota
	Opposite
	Right
)

// offset returns how many seats on from a seat the related seat is.
func (r Relation) offset() int {
	return int(r) + 1
}

func (r Relation) String() string {
	switch r {
	case Left:
		return "left"
	case Opposite:
		return "opposite"
	case Right:
		return "right"
	}
	return fmt.Sprintf("Relation(%d)", int(r))
}

var relations = [...]Relation{Left, Opposite, Right}

// Neighbour is how a player did with another player in one relation to its
// seat, with one number for each game in which that happened: the mean
// score, and the mean share of the win, of the player's seats that had the
// other there. The other may be the player itself when it holds several
// seats.
type Neighbour struct {
	Player   int
	Relation Relation
	Other    int
	Score    Sample
	Wins     Sample
}

// NewReport returns an empty report of a run.
func NewReport(h Header) (Report, error) {
	if err := h.check(); err != nil {
		return Report{}, err
	}
	different, which := distinct(h.Players)
	r := Report{
		Standings: make([]Standing, len(different)),
		cycle:     arrangements(which),
		limit:     h.Games,
	}
	for i, player := range different {
		r.Standings[i].Player = player
	}
	for i := range different {
		for j := i + 1; j < len(different); j++ {
			r.Pairs = append(r.Pairs, Pair{First: i, Second: j})
		}
	}
	r.Seatings = make([]int, len(r.cycle))
	return r, nil
}

// Add adds the next game of the run. Games are added in the order of their
// numbers, from 0. A game that is not the next, or that names impossible
// winners, is refused and changes nothing.
func (r *Report) Add(game Game) error {
	if err := admit(game, r.Games, r.limit); err != nil {
		return err
	}
	index := game.Number % len(r.cycle)
	seating := r.cycle[index]
	r.Games++
	r.Seatings[index]++

	share := winShares(game)
	players := len(r.Standings)
	for seat, player := range seating {
		standing := &r.Standings[player]
		standing.Seats++
		standing.Score += game.Scores[seat]
		if game.Faults != nil {
			standing.Faults += game.Faults[seat]
		}
	}
	// Summed in the order the winners are named, which fixes the last digit
	// of the total.
	for _, seat := range game.Winners {
		r.Standings[seating[seat]].Wins += 1 / float64(len(game.Winners))
	}

	score, wins := perPlayer(game, seating, players)
	for i := range r.Pairs {
		pair := &r.Pairs[i]
		a, b := pair.First, pair.Second
		pair.Score.Add(score[a] - score[b])
		pair.Wins.Add(wins[a] - wins[b])
	}

	for p := range players {
		for _, relation := range relations {
			for q := range players {
				held, scored, won := 0, 0.0, 0.0
				for seat, player := range seating {
					if player != p || seating[(seat+relation.offset())%engine.Seats] != q {
						continue
					}
					held++
					scored += float64(game.Scores[seat])
					won += share[seat]
				}
				if held == 0 {
					continue
				}
				neighbour := r.neighbour(p, relation, q)
				neighbour.Score.Add(scored / float64(held))
				neighbour.Wins.Add(won / float64(held))
			}
		}
	}
	return nil
}

// admit reports why a game cannot be the next one added to a summary of a
// run of limit games, of which next have been added.
func admit(game Game, next, limit int) error {
	if game.Number != next {
		return fmt.Errorf("game %d is not the next game, %d", game.Number, next)
	}
	if game.Number >= limit {
		return fmt.Errorf("game %d is not in a run of %d games", game.Number, limit)
	}
	return checkWinners(game)
}

// winShares returns the share of the win each seat holds in a game: a game
// won by k seats gives each 1/k.
func winShares(game Game) [engine.Seats]float64 {
	var share [engine.Seats]float64
	for _, seat := range game.Winners {
		share[seat] = 1 / float64(len(game.Winners))
	}
	return share
}

// perPlayer returns, for each different player of a game, the mean score
// and the mean share of the win of the seats it held. The seats are
// averaged within the game, so that the games and not the seats are the
// sample.
func perPlayer(game Game, seating arrangement, players int) (score, wins []float64) {
	share := winShares(game)
	seats := make([]int, players)
	score = make([]float64, players)
	wins = make([]float64, players)
	for seat, player := range seating {
		seats[player]++
		score[player] += float64(game.Scores[seat])
		wins[player] += share[seat]
	}
	for p := range players {
		score[p] /= float64(seats[p])
		wins[p] /= float64(seats[p])
	}
	return score, wins
}

// checkWinners reports why the winners a game names cannot be the engine's:
// one to four seats, each a seat of the table and none named twice.
func checkWinners(game Game) error {
	if len(game.Winners) < 1 || len(game.Winners) > engine.Seats {
		return fmt.Errorf("game %d names %d winners", game.Number, len(game.Winners))
	}
	var named [engine.Seats]bool
	for _, seat := range game.Winners {
		if seat < 0 || seat >= engine.Seats {
			return fmt.Errorf("game %d names seat %d a winner", game.Number, seat)
		}
		if named[seat] {
			return fmt.Errorf("game %d names seat %d a winner twice", game.Number, seat)
		}
		named[seat] = true
	}
	return nil
}

// neighbour returns the entry for a player, relation and other player,
// putting a new one in its place in the order if there is none.
func (r *Report) neighbour(player int, relation Relation, other int) *Neighbour {
	at := len(r.Neighbours)
	for i, n := range r.Neighbours {
		if n.Player == player && n.Relation == relation && n.Other == other {
			return &r.Neighbours[i]
		}
		if n.Player > player || n.Player == player && (n.Relation > relation || n.Relation == relation && n.Other > other) {
			at = i
			break
		}
	}
	r.Neighbours = append(r.Neighbours, Neighbour{})
	copy(r.Neighbours[at+1:], r.Neighbours[at:])
	r.Neighbours[at] = Neighbour{Player: player, Relation: relation, Other: other}
	return &r.Neighbours[at]
}

// FaultyRun is the line that marks a run in which a player failed to make a
// move legally.
const FaultyRun = "A player made faulty moves: this run is not valid for comparison."

// Print writes the report as tables for a person to read. The neighbours
// are written apart, by PrintNeighbours.
func (r Report) Print(w io.Writer) error {
	// A table holds its rows until Flush, which reports any failure to
	// write them; the lines between tables go through it too, so that a
	// failure anywhere is reported.
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintf(table, "%d games\n", r.Games)
	_, _ = fmt.Fprintln(table, "player\tseats\tmean score\twins\tfaults\t")
	faults := false
	for _, standing := range r.Standings {
		seats := float64(standing.Seats)
		_, _ = fmt.Fprintf(table, "%s\t%d\t%.2f\t%.1f%%\t%d\t\n", standing.Player.Name, standing.Seats,
			float64(standing.Score)/seats, 100*standing.Wins/seats, standing.Faults)
		faults = faults || standing.Faults > 0
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, r.seatingLine()); err != nil {
		return err
	}

	if len(r.Pairs) > 0 {
		_, _ = fmt.Fprintln(table, "\nDifferences are the first player less the second: a positive one favours the first. Margins are 95%.")
		_, _ = fmt.Fprintln(table, "first\tsecond\tscore\tmargin\tdeviation\twins\tmargin\t")
		for _, pair := range r.Pairs {
			_, _ = fmt.Fprintf(table, "%s\t%s\t%+.2f\t%s\t%.2f\t%+.1f%%\t%s\t\n",
				r.Standings[pair.First].Player.Name, r.Standings[pair.Second].Player.Name,
				pair.Score.Mean(), margin(pair.Score, 1, "%.2f"), pair.Score.Deviation(),
				100*pair.Wins.Mean(), margin(pair.Wins, 100, "%.1f%%"))
		}
		if err := table.Flush(); err != nil {
			return err
		}
	}

	if faults {
		_, err := fmt.Fprintln(w, FaultyRun)
		return err
	}
	return nil
}

// PrintNeighbours writes how each player did beside each other, as a table
// for a person to read. A run of one different player has no neighbours to
// tell apart, and nothing is written.
func (r Report) PrintNeighbours(w io.Writer) error {
	if len(r.Pairs) == 0 {
		return nil
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	_, _ = fmt.Fprintln(table, "Each player beside each other: how its seats did with the other in that place.")
	_, _ = fmt.Fprintln(table, "player\tbeside\tother\tgames\tmean score\tmargin\twins\tmargin\t")
	for _, n := range r.Neighbours {
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%d\t%.2f\t%s\t%.1f%%\t%s\t\n",
			r.Standings[n.Player].Player.Name, n.Relation, r.Standings[n.Other].Player.Name, n.Score.N(),
			n.Score.Mean(), margin(n.Score, 1, "%.2f"), 100*n.Wins.Mean(), margin(n.Wins, 100, "%.1f%%"))
	}
	return table.Flush()
}

// seatingLine says how many seatings the run took in turn and how often
// each was used. A whole run uses each equally by construction; the counts
// are listed if they differ, so that a fault in the cycle would show.
func (r Report) seatingLine() string {
	noun := "seatings"
	if len(r.Seatings) == 1 {
		noun = "seating"
	}
	if len(r.Seatings) == 0 {
		return "no seatings"
	}
	equal := true
	for _, count := range r.Seatings {
		equal = equal && count == r.Seatings[0]
	}
	if equal {
		return fmt.Sprintf("%d %s, each used for %d games", len(r.Seatings), noun, r.Seatings[0])
	}
	counts := make([]string, len(r.Seatings))
	for i, count := range r.Seatings {
		counts[i] = fmt.Sprint(count)
	}
	return fmt.Sprintf("%d %s, used for %s games in turn", len(r.Seatings), noun, strings.Join(counts, ", "))
}

// margin formats the margin of a sample scaled for display, or n/a when it
// has none.
func margin(s Sample, scale float64, format string) string {
	m, ok := s.Margin()
	if !ok {
		return "n/a"
	}
	return "±" + fmt.Sprintf(format, scale*m)
}
