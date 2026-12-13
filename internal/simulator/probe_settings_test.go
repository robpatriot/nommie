package simulator_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/simulator"
)

func TestParsePlayerNamesTheProbeFields(t *testing.T) {
	t.Parallel()
	p, err := simulator.ParsePlayer("rule:LeadBidShift=-1,ShiftMinHand=10")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Kind != simulator.KindRule || p.Settings == nil {
		t.Fatalf("player is %+v, want a rule player with settings", p)
	}
	want := ai.DefaultSettings()
	want.LeadBidShift = -1
	want.ShiftMinHand = 10
	if *p.Settings != want {
		t.Errorf("settings are %+v, want %+v", *p.Settings, want)
	}
}

func TestParsePlayerSetsEveryProbeField(t *testing.T) {
	t.Parallel()
	p, err := simulator.ParsePlayer("a=rule:LeadBidShift=2,FollowBidShift=-3,ShiftMinHand=4,ShiftMaxHand=9")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	s := p.Settings
	if s == nil {
		t.Fatal("no settings")
	}
	if s.LeadBidShift != 2 || s.FollowBidShift != -3 || s.ShiftMinHand != 4 || s.ShiftMaxHand != 9 {
		t.Errorf("settings are %+v", *s)
	}
}

func TestParsePlayerRefusesAFractionalProbeField(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{
		"rule:LeadBidShift=0.5",
		"rule:FollowBidShift=0.5",
		"rule:ShiftMinHand=2.5",
		"rule:ShiftMaxHand=1e1x",
	} {
		if _, err := simulator.ParsePlayer(spec); err == nil {
			t.Errorf("ParsePlayer(%q) gave no error", spec)
		}
	}
}
