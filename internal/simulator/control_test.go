package simulator_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

// controlSeed is the seed of run r of a control check with seed s: the first
// 8 bytes, big-endian, of the SHA-256 of a fixed prefix, s and r, each number
// as 8 bytes big-endian.
func controlSeed(s uint64, r int) uint64 {
	var numbers [16]byte
	binary.BigEndian.PutUint64(numbers[:8], s)
	binary.BigEndian.PutUint64(numbers[8:], uint64(r))
	sum := sha256.Sum256(append([]byte("nommie/simulator/control/v1"), numbers[:]...))
	return binary.BigEndian.Uint64(sum[:8])
}

func playersOf(t tb, specs ...string) [engine.Seats]simulator.Player {
	t.Helper()
	var players [engine.Seats]simulator.Player
	for i, spec := range specs {
		players[i] = mustPlayer(t, spec)
	}
	return players
}

// countSpread places one interval, the mean plus or minus its margin.
func countSpread(s *simulator.Spread, sample simulator.Sample) {
	margin, _ := sample.Margin()
	switch mean := sample.Mean(); {
	case mean > margin:
		s.Above++
	case -mean > margin:
		s.Below++
	default:
		s.Zero++
	}
}

// Each run has the seed derived from the check's seed and its number, and the
// counts are where the intervals of those runs fell.
func TestControlCountsWhereEachRunsIntervalsFell(t *testing.T) {
	t.Parallel()
	players := playersOf(t, "a=random", "b=random", "c=random", "b=random")
	const seed, runs, games = 4242, 30, 12
	got, err := simulator.Control(context.Background(), testBuild, players, seed, runs, games, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []simulator.ControlPair{{First: 0, Second: 1}, {First: 0, Second: 2}, {First: 1, Second: 2}}
	for r := range runs {
		h, err := simulator.NewHeader(testBuild, players, controlSeed(seed, r), games)
		if err != nil {
			t.Fatal(err)
		}
		report, _, _ := runAll(t, h, 1)
		for i, pair := range report.Pairs {
			countSpread(&want[i].Score, pair.Score)
			countSpread(&want[i].Wins, pair.Wins)
		}
	}
	if got.Seed != seed || got.Runs != runs || got.Games != games || got.Faults != 0 {
		t.Errorf("got %+v", got)
	}
	// The pairs name the players by their place in this list.
	if want := []simulator.Player{players[0], players[1], players[2]}; !reflect.DeepEqual(got.Players, want) {
		t.Errorf("players %+v, want %+v", got.Players, want)
	}
	if !reflect.DeepEqual(got.Pairs, want) {
		t.Errorf("pairs\n%+v\nwant\n%+v", got.Pairs, want)
	}
}

// The row holds the pair's six counts in order, and only a run with a faulty
// move is marked.
func TestControlPrint(t *testing.T) {
	t.Parallel()
	for faults, marked := range map[int]bool{0: false, 1: true} {
		result := simulator.ControlResult{
			Players: []simulator.Player{{Name: "a"}, {Name: "b"}},
			Pairs:   []simulator.ControlPair{{First: 0, Second: 1, Score: simulator.Spread{Above: 1, Zero: 2, Below: 3}, Wins: simulator.Spread{Above: 4, Zero: 5, Below: 6}}},
			Faults:  faults,
		}
		var out bytes.Buffer
		if err := result.Print(&out); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(tableRows(out.String()), "a b 1 2 3 4 5 6") {
			t.Errorf("no row gives the six counts in order:\n%s", out.String())
		}
		if strings.Contains(out.String(), "not valid for comparison") != marked {
			t.Errorf("%d faulty moves:\n%s", faults, out.String())
		}
	}
}
