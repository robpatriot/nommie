package simulator_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
	"github.com/robpatriot/nommie/internal/simulator"
)

func TestParsePlayerRejectsInexactNames(t *testing.T) {
	t.Parallel()
	errs := []string{
		// A name that differs from the field in case.
		"reckoner:sidelength=0.6",
		"reckoner:SIDELENGTH=0.6",
		"reckoner:ruffVoid=0.5",
		// Two spellings of one field, and one field twice.
		"reckoner:SideLength=0.6,sidelength=0.3",
		"reckoner:sidelength=0.6,SideLength=0.6",
		"reckoner:RuffVoid=0.5,RuffVoid=0.25",
		// A null that would pass for a setting made.
		"reckoner:SideLength=null",
		"reckoner:RuffVoid=null",
		// Nothing after the colon.
		"reckoner:",
	}
	for _, spec := range errs {
		t.Run(spec, func(t *testing.T) {
			t.Parallel()
			if p, err := simulator.ParsePlayer(spec); err == nil {
				t.Errorf("ParsePlayer(%q) = %+v, want an error", spec, p)
			}
		})
	}
}

func TestBadHeadersAreRefused(t *testing.T) {
	t.Parallel()
	defaults := reckoner.DefaultSettings()
	// One Reckoner and three random: a cycle of 4 seatings.
	valid := func(t *testing.T) simulator.Header {
		return newHeader(t, 1, 4, "reckoner", "random", "random", "random")
	}
	tests := []struct {
		name   string
		change func(h *simulator.Header)
	}{
		{"wrong format", func(h *simulator.Header) { h.Format = "nommie-simulator/0" }},
		{"empty format", func(h *simulator.Header) { h.Format = "" }},
		{"games not a whole cycle", func(h *simulator.Header) { h.Games = 3 }},
		{"games just over a cycle", func(h *simulator.Header) { h.Games = 5 }},
		{"zero games", func(h *simulator.Header) { h.Games = 0 }},
		{"negative games", func(h *simulator.Header) { h.Games = -4 }},
		{"unknown kind", func(h *simulator.Header) { h.Players[1].Kind = "other" }},
		{"reckoner without settings", func(h *simulator.Header) { h.Players[0].Settings = nil }},
		{"random with settings", func(h *simulator.Header) { h.Players[2].Settings = &defaults }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := valid(t)
			tt.change(&h)
			if _, _, _, err := simulator.Run(context.Background(), h, &bytes.Buffer{}, 1); err == nil {
				t.Error("Run accepted the header")
			}
			if g, err := simulator.Play(h, 0); err == nil {
				t.Errorf("Play accepted the header and gave %+v", g)
			}
		})
	}
}

func TestPlayRefusesAGameOutsideTheRun(t *testing.T) {
	t.Parallel()
	h := cheap(t, 1, 2)
	for _, n := range []int{-1, h.Games, h.Games + 1, 1000} {
		if g, err := simulator.Play(h, n); err == nil {
			t.Errorf("Play(%d) in a run of %d games gave %+v, want an error", n, h.Games, g)
		}
	}
}

func TestRunWithACancelledContext(t *testing.T) {
	t.Parallel()
	h := cheap(t, 3, 40)
	for _, workers := range []int{1, 8} {
		t.Run(fmt.Sprintf("%d workers", workers), func(t *testing.T) {
			t.Parallel()
			// A fault in the order of checks would show on some runs only,
			// so the run is repeated.
			for range 200 {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				var buf bytes.Buffer
				_, _, _, err := simulator.Run(ctx, h, &buf, workers)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Run returned %v, want an error wrapping context.Canceled", err)
				}
				lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
				if len(lines) != 1 || buf.Len() == 0 {
					t.Fatalf("record has %d lines, want the header line only:\n%s", len(lines), buf.Bytes())
				}
				var header simulator.Header
				if err := json.Unmarshal([]byte(lines[0]), &header); err != nil {
					t.Fatalf("decoding header: %v", err)
				}
				if header != h {
					t.Fatalf("first line is %+v, want %+v", header, h)
				}
			}
		})
	}
}
