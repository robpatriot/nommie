package simulator_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/simulator"
)

func TestParsePlayerRefusesRemovedSettings(t *testing.T) {
	t.Parallel()
	specs := []string{
		"rule:ReadBids=false",
		"rule:OverbidChance=false",
		"rule:ReadNeeds=false",
		"rule:AnticipateLost=false",
		"rule:SpoilWhenLost=false",
		"rule:Alignment=0.7",
		"rule:LaterBidFloor=0.3",
		"rule:WillNeeding=0.95",
		"rule:WillOnTarget=0.15",
		"rule:WillOver=0.8",
	}
	for _, spec := range specs {
		t.Run(spec, func(t *testing.T) {
			t.Parallel()
			if p, err := simulator.ParsePlayer(spec); err == nil {
				t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
			}
		})
	}
}
