package simulator

import "github.com/robpatriot/nommie/internal/engine"

// arrangement says which player holds each seat, as an index into the
// distinct players of a run.
type arrangement [engine.Seats]int

// distinct returns the different players among the four named, in the order
// first named, and for each of the four which of those it is.
func distinct(players [engine.Seats]Player) ([]Player, [engine.Seats]int) {
	var different []Player
	var which [engine.Seats]int
	for i, p := range players {
		which[i] = -1
		for j, d := range different {
			if p.same(d) {
				which[i] = j
				break
			}
		}
		if which[i] < 0 {
			which[i] = len(different)
			different = append(different, p)
		}
	}
	return different, which
}

// arrangements returns every different way to seat the four players, in a
// fixed order. Four different players give 24; copies of one player give
// fewer, since swapping two copies changes nothing.
//
// A run takes them in turn, so over a whole number of cycles every player
// holds each seat equally often and has each other player to its left, to
// its right and opposite equally often.
func arrangements(which [engine.Seats]int) []arrangement {
	var all []arrangement
	seen := make(map[arrangement]bool)
	var place func(seat int, used [engine.Seats]bool, a arrangement)
	place = func(seat int, used [engine.Seats]bool, a arrangement) {
		if seat == engine.Seats {
			if !seen[a] {
				seen[a] = true
				all = append(all, a)
			}
			return
		}
		for i, taken := range used {
			if taken {
				continue
			}
			used[i] = true
			a[seat] = which[i]
			place(seat+1, used, a)
			used[i] = false
		}
	}
	place(0, [engine.Seats]bool{}, arrangement{})
	return all
}
