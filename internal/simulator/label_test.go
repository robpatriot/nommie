package simulator_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/engine"
	"github.com/robpatriot/nommie/internal/simulator"
)

// A label is one or more ASCII letters and digits before an equals sign.
func TestParsePlayerWithALabel(t *testing.T) {
	t.Parallel()
	def := reckoner.DefaultSettings()

	t.Run("reckoner", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "a=reckoner")
		if p.Kind != simulator.KindReckoner || p.Label != "a" || p.Name != "a=reckoner" || p.Settings == nil || *p.Settings != def {
			t.Errorf("got %+v, want a Reckoner labelled a with the defaults", p)
		}
	})
	t.Run("reckoner with a setting", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "b=reckoner:RuffVoid=0.5")
		want := def
		want.RuffVoid = 0.5
		if p.Kind != simulator.KindReckoner || p.Label != "b" || p.Name != "b=reckoner:RuffVoid=0.5" || p.Settings == nil || *p.Settings != want {
			t.Errorf("got %+v, want label b with settings %+v", p, want)
		}
	})
	t.Run("random", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "x=random")
		if p.Kind != ai.Random || p.Label != "x" || p.Name != "x=random" || p.Settings != nil {
			t.Errorf("got %+v, want a random player labelled x", p)
		}
	})
	t.Run("letters and digits", func(t *testing.T) {
		t.Parallel()
		for _, label := range []string{"A", "z", "7", "Ab3", "0a9Z"} {
			if p := parse(t, label+"=reckoner"); p.Label != label {
				t.Errorf("label of %q = %q", label+"=reckoner", p.Label)
			}
		}
	})
	t.Run("no label", func(t *testing.T) {
		t.Parallel()
		for _, spec := range []string{"random", "reckoner", "reckoner:RuffVoid=0.5"} {
			if p := parse(t, spec); p.Label != "" || p.Name != spec {
				t.Errorf("%q: label %q, name %q", spec, p.Label, p.Name)
			}
		}
	})
	t.Run("an equals sign after the colon is a setting", func(t *testing.T) {
		t.Parallel()
		p := parse(t, "reckoner:SideLength=0.6")
		want := def
		want.SideLength = 0.6
		if p.Label != "" || p.Settings == nil || *p.Settings != want {
			t.Errorf("got %+v, want no label and SideLength 0.6", p)
		}
		q := parse(t, "c=reckoner:SideLength=0.6")
		if q.Label != "c" || q.Settings == nil || *q.Settings != want {
			t.Errorf("got %+v, want label c and SideLength 0.6", q)
		}
	})
	for _, spec := range []string{"=reckoner", "a b=reckoner", "a-b=reckoner", "a=", "a_b=reckoner", "é=reckoner", "a=other", "a=random:x=1"} {
		t.Run("error "+spec, func(t *testing.T) {
			t.Parallel()
			if p, err := simulator.ParsePlayer(spec); err == nil {
				t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
			}
		})
	}
}

// Two players are the same only when kind, settings and label are all equal.
func TestLabelsMakeDifferentPlayers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		specs   []string
		players int
		cycle   int
	}{
		{"one label on one copy", []string{"a=reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"}, 2, 4},
		{"four labels", []string{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "c=reckoner:SampleDeals=0", "d=reckoner:SampleDeals=0"}, 4, 24},
		{"a label on two copies", []string{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"}, 2, 6},
		{"no labels", []string{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"}, 1, 1},
		{"one label on all four", []string{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0"}, 1, 1},
		{"equal settings under one label", []string{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0,SideLength=0.3", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0"}, 2, 6},
		{"different settings under one label", []string{"a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0,SideLength=0.6", "a=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0"}, 2, 4},
		{"one label on two kinds", []string{"a=reckoner:SampleDeals=0", "a=random", "a=random", "a=random"}, 2, 4},
		{"labelled random beside random", []string{"a=random", "random", "random", "random"}, 2, 4},
		{"labels are case sensitive", []string{"a=reckoner:SampleDeals=0", "A=reckoner:SampleDeals=0", "a=reckoner:SampleDeals=0", "A=reckoner:SampleDeals=0"}, 2, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHeader(t, 1, 1, tt.specs...)
			if got := h.Cycle(); got != tt.cycle {
				t.Errorf("cycle = %d, want %d", got, tt.cycle)
			}
			if h.Games != tt.cycle {
				t.Errorf("games = %d, want a whole cycle of %d", h.Games, tt.cycle)
			}
			r, err := simulator.NewReport(h)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Standings) != tt.players {
				t.Errorf("%d different players, want %d", len(r.Standings), tt.players)
			}
		})
	}
}

// The label is in the header as "label" when there is one and is absent
// otherwise.
func TestHeaderCarriesTheLabelOnlyWhenThereIsOne(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		specs []string
		want  [engine.Seats]string
	}{
		{"all labelled", []string{"a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "c=reckoner:SampleDeals=0", "d=reckoner:SampleDeals=0"}, [engine.Seats]string{"a", "b", "c", "d"}},
		{"none labelled", []string{"reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "random", "reckoner:SampleDeals=0,RuffVoid=0.5"}, [engine.Seats]string{}},
		{"mixed", []string{"a=reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "x=random", "random"}, [engine.Seats]string{"a", "", "x", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHeader(t, 1, 1, tt.specs...)
			data, err := json.Marshal(h)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Players []map[string]any `json:"players"`
			}
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if len(decoded.Players) != engine.Seats {
				t.Fatalf("%d players in the header", len(decoded.Players))
			}
			for seat, p := range decoded.Players {
				label, present := p["label"]
				if tt.want[seat] == "" {
					if present {
						t.Errorf("seat %d is unlabelled but has label %v: %s", seat, label, data)
					}
					continue
				}
				if label != tt.want[seat] {
					t.Errorf("seat %d: label = %v (present: %v), want %q", seat, label, present, tt.want[seat])
				}
			}
			var back simulator.Header
			if err := json.Unmarshal(data, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, h) {
				t.Errorf("header read back is %+v, want %+v", back, h)
			}
		})
	}
}

func TestFormatIsUnchanged(t *testing.T) {
	t.Parallel()
	if simulator.Format != "nommie-simulator/1" {
		t.Errorf("Format = %q", simulator.Format)
	}
}

// A label changes nothing about how a player plays.
func TestALabelledPlayerPlaysAsTheUnlabelledOne(t *testing.T) {
	t.Parallel()
	labelled := newHeader(t, 21, 24, "a=reckoner:SampleDeals=0", "b=reckoner:SampleDeals=0", "c=reckoner:SampleDeals=0", "d=reckoner:SampleDeals=0")
	plain := newHeader(t, 21, 24, "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0", "reckoner:SampleDeals=0")
	if labelled.Games != 24 || plain.Games != 24 {
		t.Fatalf("games %d and %d, want 24", labelled.Games, plain.Games)
	}
	for _, n := range []int{0, 1, 13} {
		a, b := play(t, labelled, n), play(t, plain, n)
		if a.Scores != b.Scores || !reflect.DeepEqual(a.Winners, b.Winners) {
			t.Errorf("game %d: labelled gave scores %v and winners %v, unlabelled %v and %v", n, a.Scores, a.Winners, b.Scores, b.Winners)
		}
	}
}
