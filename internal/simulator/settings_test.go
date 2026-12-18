package simulator_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/simulator"
)

const samplingSpec = "reckoner:SampleDeals=10,SampleWork=50000,SampleMargin=0.5"

func samplingSettings() reckoner.Settings {
	want := reckoner.DefaultSettings()
	want.SampleDeals = 10
	want.SampleWork = 50000
	want.SampleMargin = 0.5
	return want
}

// recordedSpec differs from the defaults in all three sampling settings but
// turns sampling off, so that the run it is recorded from stays quick.
const recordedSpec = "reckoner:SampleDeals=0,SampleWork=50000,SampleMargin=0.5"

func TestParsePlayerReadsTheSamplingSettings(t *testing.T) {
	t.Parallel()
	p := parse(t, samplingSpec)
	if p.Name != samplingSpec || p.Kind != simulator.KindReckoner || p.Settings == nil {
		t.Fatalf("got %+v", p)
	}
	if *p.Settings != samplingSettings() {
		t.Errorf("settings = %+v, want %+v", *p.Settings, samplingSettings())
	}
}

func TestParsePlayerRefusesBadSamplingValues(t *testing.T) {
	t.Parallel()
	for _, spec := range []string{
		"reckoner:SampleDeals=0.5",
		"reckoner:SampleDeals=\"10\"",
		"reckoner:SampleWork=true",
		"reckoner:SampleMargin=\"0.5\"",
		"reckoner:SampleDeals=",
		"reckoner:SampleDeals=10,SampleDeals=20",
	} {
		if p, err := simulator.ParsePlayer(spec); err == nil {
			t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
		}
	}
}

func TestHeaderRecordsTheSamplingSettings(t *testing.T) {
	t.Parallel()
	h := newHeader(t, 3, 4, recordedSpec, "random", "random", "random")
	data, _ := record(t, h, 1)

	scanner := bufio.NewScanner(bytes.NewReader(data))
	if !scanner.Scan() {
		t.Fatal("the record is empty")
	}
	var header simulator.Header
	if err := json.Unmarshal(scanner.Bytes(), &header); err != nil {
		t.Fatalf("decoding header: %v", err)
	}
	got := header.Players[0]
	if got.Name != recordedSpec || got.Settings == nil {
		t.Fatalf("header's first player is %+v", got)
	}
	want := samplingSettings()
	want.SampleDeals = 0
	if *got.Settings != want {
		t.Errorf("header records %+v, want %+v", *got.Settings, want)
	}
	// A setting left out would decode as 0 too, so look for each by name.
	var raw struct {
		Players []struct {
			Settings map[string]json.RawMessage `json:"settings"`
		} `json:"players"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
		t.Fatalf("decoding header: %v", err)
	}
	for name, value := range map[string]string{"SampleDeals": "0", "SampleWork": "50000", "SampleMargin": "0.5"} {
		if got := string(raw.Players[0].Settings[name]); got != value {
			t.Errorf("header records %s as %q, want %q", name, got, value)
		}
	}
}
