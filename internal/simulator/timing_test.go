package simulator_test

import (
	"bytes"
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robpatriot/nommie/internal/simulator"
)

// Play keeps its signature.
var _ func(simulator.Header, int) (simulator.Game, error) = simulator.Play

// Each different player has one timing, in the order of the standings.
func TestTimingHasOneEntryForEachDifferentPlayerInTheOrderOfTheStandings(t *testing.T) {
	t.Parallel()
	for _, l := range realLineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 61, 1, l.specs...)
			report, timing, _ := runAll(t, h, 2)
			if len(timing.Players) != len(report.Standings) {
				t.Fatalf("%d timings for %d standings", len(timing.Players), len(report.Standings))
			}
			for i, p := range timing.Players {
				if p.Player.Name != report.Standings[i].Player.Name || p.Player.Label != report.Standings[i].Player.Label {
					t.Errorf("timing %d is for %q, the standing is for %q", i, p.Player.Name, report.Standings[i].Player.Name)
				}
				if p.Decisions < 1 {
					t.Errorf("%q made %d decisions", p.Player.Name, p.Decisions)
				}
				if p.Total < 0 || p.Longest < 0 || p.Longest > p.Total {
					t.Errorf("%q: total %v, longest %v", p.Player.Name, p.Total, p.Longest)
				}
			}
		})
	}
}

// A player in three seats makes more decisions than one in a single seat.
func TestDecisionsAreCreditedToTheSeatedPlayers(t *testing.T) {
	t.Parallel()
	h := makeHeader(t, 62, 4, "reckoner:SampleDeals=0", "random", "random", "random")
	_, timing, _ := runAll(t, h, 2)
	if len(timing.Players) != 2 {
		t.Fatalf("%d timings", len(timing.Players))
	}
	if reckoner, random := timing.Players[0].Decisions, timing.Players[1].Decisions; random <= reckoner {
		t.Errorf("the random player in three seats made %d decisions, Reckoner in one made %d", random, reckoner)
	}
}

// The decisions each player makes are the same on any number of workers.
func TestDecisionsDoNotDependOnTheWorkers(t *testing.T) {
	t.Parallel()
	for _, l := range realLineups {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			h := makeHeader(t, 63, 1, l.specs...)
			if l.name == "four labelled copies" {
				// One cycle of 24 reckoner games is enough; keep the others small.
				h = makeHeader(t, 63, 24, l.specs...)
			}
			_, one, _ := runAll(t, h, 1)
			for _, workers := range []int{2, 6} {
				_, several, _ := runAll(t, h, workers)
				if len(one.Players) != len(several.Players) {
					t.Fatalf("%d timings on 1 worker, %d on %d", len(one.Players), len(several.Players), workers)
				}
				for i := range one.Players {
					if one.Players[i].Decisions != several.Players[i].Decisions {
						t.Errorf("player %d: %d decisions on 1 worker, %d on %d", i, one.Players[i].Decisions, several.Players[i].Decisions, workers)
					}
				}
			}
		})
	}
}

// No reading of the clock reaches a result. Inside a bubble the clock stands
// still at another date.
func TestNoReadingOfTheClockReachesAResult(t *testing.T) {
	t.Parallel()
	for _, workers := range []int{1, 3} {
		h := makeHeader(t, 64, 8, "reckoner:SampleDeals=0", "random", "random", "random")
		outsideReport, outsideTiming, outsideRecord := runAll(t, h, workers)
		outside := time.Now()

		synctest.Test(t, func(t *testing.T) {
			if time.Since(outside).Abs() < 24*time.Hour {
				t.Fatalf("the clock in the bubble reads %v, not another date than %v", time.Now(), outside)
			}
			var record bytes.Buffer
			report, _, timing, err := simulator.Run(context.Background(), h, &record, workers)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !bytes.Equal(record.Bytes(), outsideRecord) {
				t.Errorf("the record inside the bubble differs from the record outside it on %d workers", workers)
			}
			if !reflect.DeepEqual(report, outsideReport) {
				t.Errorf("the report inside the bubble differs from the report outside it on %d workers", workers)
			}
			// The clock never moved, so no decision took any time, but the
			// decisions were counted all the same.
			if len(timing.Players) != len(outsideTiming.Players) {
				t.Fatalf("%d timings, want %d", len(timing.Players), len(outsideTiming.Players))
			}
			for i, p := range timing.Players {
				if p.Decisions != outsideTiming.Players[i].Decisions {
					t.Errorf("player %d: %d decisions inside the bubble, %d outside", i, p.Decisions, outsideTiming.Players[i].Decisions)
				}
				if p.Total != 0 || p.Longest != 0 {
					t.Errorf("player %d: total %v, longest %v on a clock that stood still", i, p.Total, p.Longest)
				}
			}
		})
	}
}
