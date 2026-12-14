package simulator_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/simulator"
)

// Criterion 11.
func TestParsePlayerAcceptsReckoner(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{"reckoner", "a=reckoner", "reckoner:RuffVoid=0.5"} {
		p, err := simulator.ParsePlayer(spec)
		if err != nil {
			t.Fatalf("ParsePlayer(%q): %v", spec, err)
		}
		if p.Kind != "reckoner" || p.Settings == nil {
			t.Errorf("ParsePlayer(%q) = %+v, want kind reckoner with settings", spec, p)
		}
	}
	p := parse(t, "reckoner:RuffVoid=0.5")
	want := reckoner.DefaultSettings()
	want.RuffVoid = 0.5
	if *p.Settings != want {
		t.Errorf("settings %+v, want %+v", *p.Settings, want)
	}
	if def := parse(t, "reckoner"); *def.Settings != reckoner.DefaultSettings() {
		t.Errorf("settings %+v, want the defaults", *def.Settings)
	}
}

// Criterion 12.
func TestParsePlayerRefusesTheOldKindAndNamesTheKinds(t *testing.T) {
	t.Parallel()
	p, err := simulator.ParsePlayer("rule")
	if err == nil {
		t.Fatalf("ParsePlayer(\"rule\") = %+v, want an error", p)
	}
	for _, kind := range []string{"random", "reckoner"} {
		if !strings.Contains(err.Error(), kind) {
			t.Errorf("error %q does not name the kind %q", err, kind)
		}
	}
}

// Criterion 13.
func TestReplayRefusesARecordOfTheOldKind(t *testing.T) {
	t.Parallel()
	h := recordHeader8(t)
	h.Players[0].Kind = "rule"
	input := recordText(t, append([]any{h}, plainGames(0, 8)...)...)

	rr, err := simulator.OpenRecord(strings.NewReader(input))
	if err == nil {
		_, _, err = simulator.Replay(context.Background(), testBuild, rr, 1)
	}
	if err == nil {
		t.Fatal("a record naming a player of kind rule was replayed")
	}
	if !strings.Contains(err.Error(), "rule") {
		t.Errorf("error %q does not name the unknown kind", err)
	}
}
