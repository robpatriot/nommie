package simulator_test

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"reflect"
	"testing"

	"pgregory.net/rapid"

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

var controlLineups = []struct {
	name    string
	specs   []string
	players int
	pairs   [][2]int
}{
	{"two players", []string{"a=random", "b=random", "b=random", "b=random"}, 2, [][2]int{{0, 1}}},
	{"three players", []string{"a=random", "b=random", "c=random", "b=random"}, 3, [][2]int{{0, 1}, {0, 2}, {1, 2}}},
}

// Each run has the seed derived from the check's seed and its number, and the
// counts are where the intervals of those runs fell.
func TestControlCountsWhereEachRunsIntervalsFell(t *testing.T) {
	t.Parallel()
	for _, l := range controlLineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			players := playersOf(t, l.specs...)
			const seed, runs, games = 4242, 30, 12
			got, err := simulator.Control(context.Background(), testBuild, players, seed, runs, games, 3)
			if err != nil {
				t.Fatal(err)
			}

			want := make([]simulator.ControlPair, len(l.pairs))
			for i, p := range l.pairs {
				want[i] = simulator.ControlPair{First: p[0], Second: p[1]}
			}
			var wantGames int
			for r := range runs {
				h, err := simulator.NewHeader(testBuild, players, controlSeed(seed, r), games)
				if err != nil {
					t.Fatal(err)
				}
				wantGames = h.Games
				report, _, _, err := simulator.Run(context.Background(), h, io.Discard, 1)
				if err != nil {
					t.Fatal(err)
				}
				for i, pair := range report.Pairs {
					countSpread(&want[i].Score, pair.Score)
					countSpread(&want[i].Wins, pair.Wins)
				}
			}

			if got.Seed != seed || got.Runs != runs || got.Games != wantGames {
				t.Errorf("seed %d, runs %d, games %d; want %d, %d, %d", got.Seed, got.Runs, got.Games, seed, runs, wantGames)
			}
			if len(got.Players) != l.players {
				t.Errorf("%d players: %+v", len(got.Players), got.Players)
			}
			if got.Faults != 0 {
				t.Errorf("Faults = %d, want 0 for players that make no faulty move", got.Faults)
			}
			if !reflect.DeepEqual(got.Pairs, want) {
				t.Errorf("pairs\n%+v\nwant\n%+v", got.Pairs, want)
			}
			for _, p := range got.Pairs {
				if p.Score.Above+p.Score.Zero+p.Score.Below != runs || p.Wins.Above+p.Wins.Zero+p.Wins.Below != runs {
					t.Errorf("pair (%d,%d) counts %+v and %+v do not add up to %d", p.First, p.Second, p.Score, p.Wins, runs)
				}
			}
		})
	}
}

func TestControlResultNamesTheDifferentPlayers(t *testing.T) {
	t.Parallel()
	players := playersOf(t, "a=random", "b=random", "c=random", "b=random")
	got, err := simulator.Control(context.Background(), testBuild, players, 1, 1, 12, 2)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got.Players {
		names = append(names, p.Name)
	}
	if !reflect.DeepEqual(names, []string{"a=random", "b=random", "c=random"}) {
		t.Errorf("players %v", names)
	}
}

// The games of each run are rounded up to a whole number of cycles.
func TestControlRoundsGamesUpToACycle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		specs []string
		games int
		want  int
	}{
		{[]string{"a=random", "b=random", "b=random", "b=random"}, 5, 8},
		{[]string{"a=random", "b=random", "b=random", "b=random"}, 8, 8},
		{[]string{"a=random", "b=random", "c=random", "b=random"}, 1, 12},
		{[]string{"a=random", "a=random", "b=random", "b=random"}, 7, 12},
	}
	for _, tt := range tests {
		got, err := simulator.Control(context.Background(), testBuild, playersOf(t, tt.specs...), 3, 2, tt.games, 2)
		if err != nil {
			t.Fatal(err)
		}
		if got.Games != tt.want || got.Runs != 2 {
			t.Errorf("%v with %d games: %d games in %d runs, want %d in 2", tt.specs, tt.games, got.Games, got.Runs, tt.want)
		}
	}
}

// The same arguments give the same result on any number of workers.
func TestControlIsRepeatableOnAnyNumberOfWorkers(t *testing.T) {
	t.Parallel()
	for _, l := range controlLineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			players := playersOf(t, l.specs...)
			run := func(seed uint64, workers int) simulator.ControlResult {
				got, err := simulator.Control(context.Background(), testBuild, players, seed, 12, 12, workers)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			base := run(7, 1)
			for _, workers := range []int{1, 4} {
				if again := run(7, workers); !reflect.DeepEqual(base, again) {
					t.Errorf("on %d workers: %+v, want %+v", workers, again, base)
				}
			}
		})
	}
}

// The counts for each pair add up to the runs, whatever the players and runs.
func TestControlCountsAddUpToTheRuns(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		specs := rapid.SampledFrom([][]string{
			{"a=random", "b=random", "b=random", "b=random"},
			{"a=random", "a=random", "b=random", "b=random"},
			{"a=random", "b=random", "c=random", "d=random"},
		}).Draw(t, "players")
		players := playersOf(t, specs...)
		runs := rapid.IntRange(1, 4).Draw(t, "runs")
		seed := rapid.Uint64().Draw(t, "seed")
		got, err := simulator.Control(context.Background(), testBuild, players, seed, runs, 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		if got.Runs != runs || got.Seed != seed {
			t.Fatalf("runs %d and seed %d, want %d and %d", got.Runs, got.Seed, runs, seed)
		}
		count := len(got.Players)
		if len(got.Pairs) != count*(count-1)/2 {
			t.Fatalf("%d pairs for %d players", len(got.Pairs), count)
		}
		next := 0
		for i := range count {
			for j := i + 1; j < count; j++ {
				p := got.Pairs[next]
				next++
				if p.First != i || p.Second != j {
					t.Fatalf("pair %d is (%d,%d), want (%d,%d)", next-1, p.First, p.Second, i, j)
				}
				for _, s := range []simulator.Spread{p.Score, p.Wins} {
					if s.Above < 0 || s.Zero < 0 || s.Below < 0 || s.Above+s.Zero+s.Below != runs {
						t.Fatalf("pair (%d,%d): %+v does not add up to %d", i, j, s, runs)
					}
				}
			}
		}
	})
}

// A check with no pair to compare, no run or an interrupt is an error.
func TestControlRefuses(t *testing.T) {
	t.Parallel()
	good := playersOf(t, "a=random", "b=random", "b=random", "b=random")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name    string
		ctx     context.Context
		players [engine.Seats]simulator.Player
		runs    int
	}{
		{"zero runs", context.Background(), good, 0},
		{"negative runs", context.Background(), good, -3},
		{"four copies", context.Background(), playersOf(t, "random", "random", "random", "random"), 2},
		{"four copies of a Reckoner", context.Background(), playersOf(t, "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"), 2},
		{"four copies under one label", context.Background(), playersOf(t, "a=random", "a=random", "a=random", "a=random"), 2},
		{"four copies with equal settings", context.Background(), playersOf(t, "reckoner:SampleDeals=0", "reckoner:SampleDeals=0,SideLength=0.3", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"), 2},
		{"an interrupt", cancelled, good, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got, err := simulator.Control(tt.ctx, testBuild, tt.players, 1, tt.runs, 4, 2); err == nil {
				t.Errorf("Control gave %+v and no error", got)
			}
		})
	}
}
