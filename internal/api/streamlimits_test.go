package api_test

import (
	"testing"

	"github.com/robpatriot/nommie/internal/api"
)

func TestTheDefaultLimitsOnOpenStreams(t *testing.T) {
	if got := api.DefaultLimits.StreamsPerUser; got != 20 {
		t.Errorf("StreamsPerUser = %d, want 20", got)
	}
	if got := api.DefaultLimits.StreamsPerAddress; got != 100 {
		t.Errorf("StreamsPerAddress = %d, want 100", got)
	}
}

func TestTheHandlerPanicsOnAStreamLimitBelowOne(t *testing.T) {
	for name, change := range map[string]func(*api.Limits){
		"no streams for a user":         func(l *api.Limits) { l.StreamsPerUser = 0 },
		"less than none for a user":     func(l *api.Limits) { l.StreamsPerUser = -1 },
		"no streams for an address":     func(l *api.Limits) { l.StreamsPerAddress = 0 },
		"less than none for an address": func(l *api.Limits) { l.StreamsPerAddress = -1 },
		"neither limit is named at all": func(l *api.Limits) { l.StreamsPerUser, l.StreamsPerAddress = 0, 0 },
	} {
		t.Run(name, func(t *testing.T) {
			limits := api.DefaultLimits
			change(&limits)
			cfg := api.Config{Log: discard(), Auth: signedOutOnly(t), Limits: limits}
			defer func() {
				if recover() == nil {
					t.Errorf("NewHandler with %d streams for a user and %d for an address did not panic",
						limits.StreamsPerUser, limits.StreamsPerAddress)
				}
			}()
			api.NewHandler(cfg)
		})
	}
}

func TestTheHandlerTakesAStreamLimitOfOne(t *testing.T) {
	limits := api.DefaultLimits
	limits.StreamsPerUser, limits.StreamsPerAddress = 1, 1
	if api.NewHandler(api.Config{Log: discard(), Auth: signedOutOnly(t), Limits: limits}) == nil {
		t.Error("NewHandler returned no handler")
	}
}
