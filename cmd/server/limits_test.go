package main

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

func TestServerLimitsDefaultBurstKeepsDefaults(t *testing.T) {
	if got := serverLimits(0); got != api.DefaultLimits {
		t.Errorf("serverLimits(0) = %+v, want api.DefaultLimits %+v", got, api.DefaultLimits)
	}
}

func TestServerLimitsSignInBurstReplacesOnlyTheBurst(t *testing.T) {
	got := serverLimits(40)
	if want := (ratelimit.Limit{Burst: 40, Every: 6 * time.Second}); got.SignIn != want {
		t.Errorf("SignIn = %+v, want %+v", got.SignIn, want)
	}
	if got.Calls != api.DefaultLimits.Calls {
		t.Errorf("Calls = %+v, want api.DefaultLimits.Calls %+v", got.Calls, api.DefaultLimits.Calls)
	}
}
