package simulator_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

// A game of any kind can be played from its header.
func TestAGameOfEachKindIsPlayed(t *testing.T) {
	t.Parallel()
	for _, kind := range ai.Personalities() {
		spec := kind
		if kind == simulator.KindReckoner {
			// The test is of the simulator; sampling would only slow it.
			spec += ":SampleDeals=0"
		}
		var players [engine.Seats]simulator.Player
		for i := range players {
			players[i] = mustPlayer(t, spec)
		}
		h, err := simulator.NewHeader(testBuild, players, 1, 1)
		if err != nil {
			t.Fatalf("%s: NewHeader: %v", kind, err)
		}
		g, err := simulator.Play(h, 0)
		if err != nil {
			t.Fatalf("%s: Play: %v", kind, err)
		}
		if g.Faults != nil {
			t.Errorf("%s: faults %v", kind, *g.Faults)
		}
	}
}
