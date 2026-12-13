package simulator_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/simulator"
)

func TestParsePlayerAcceptsTrumpLaterDiscount(t *testing.T) {
	t.Parallel()
	p, err := simulator.ParsePlayer("rule:TrumpLaterDiscount=0.7")
	if err != nil {
		t.Fatalf("ParsePlayer: %v", err)
	}
	want := ai.DefaultSettings()
	want.TrumpLaterDiscount = 0.7
	if p.Settings == nil || *p.Settings != want {
		t.Errorf("got %+v, want settings %+v", p.Settings, want)
	}
}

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
		"rule:LeadBidShift=1",
		"rule:FollowBidShift=1",
		"rule:ShiftMinHand=10",
		"rule:ShiftMaxHand=13",
		"rule:RuffSingleton=0.3",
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
