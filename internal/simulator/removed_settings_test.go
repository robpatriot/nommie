package simulator_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/simulator"
)

func TestParsePlayerAcceptsTrumpLaterDiscount(t *testing.T) {
	t.Parallel()
	p, err := simulator.ParsePlayer("reckoner:TrumpLaterDiscount=0.7")
	if err != nil {
		t.Fatalf("ParsePlayer: %v", err)
	}
	want := reckoner.DefaultSettings()
	want.TrumpLaterDiscount = 0.7
	if p.Settings == nil || *p.Settings != want {
		t.Errorf("got %+v, want settings %+v", p.Settings, want)
	}
}

func TestParsePlayerRefusesRemovedSettings(t *testing.T) {
	t.Parallel()
	specs := []string{
		"reckoner:ReadBids=false",
		"reckoner:OverbidChance=false",
		"reckoner:ReadNeeds=false",
		"reckoner:AnticipateLost=false",
		"reckoner:SpoilWhenLost=false",
		"reckoner:Alignment=0.7",
		"reckoner:LaterBidFloor=0.3",
		"reckoner:WillNeeding=0.95",
		"reckoner:WillOnTarget=0.15",
		"reckoner:WillOver=0.8",
		"reckoner:LeadBidShift=1",
		"reckoner:FollowBidShift=1",
		"reckoner:ShiftMinHand=10",
		"reckoner:ShiftMaxHand=13",
		"reckoner:RuffSingleton=0.3",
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
