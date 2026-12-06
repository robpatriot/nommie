package api_test

import (
	"testing"
	"time"

	"github.com/robpatriot/nommie/internal/api"
	"github.com/robpatriot/nommie/internal/ratelimit"
)

// The table of "Rate limits": calls 300 then 50 a second; the sign-in
// endpoints 10 then one every 6 seconds.
func TestDefaultLimitsAreThoseOfTheSpecification(t *testing.T) {
	if want := (ratelimit.Limit{Burst: 300, Every: 20 * time.Millisecond}); api.DefaultLimits.Calls != want {
		t.Errorf("Calls = %+v, want %+v", api.DefaultLimits.Calls, want)
	}
	if want := (ratelimit.Limit{Burst: 10, Every: 6 * time.Second}); api.DefaultLimits.SignIn != want {
		t.Errorf("SignIn = %+v, want %+v", api.DefaultLimits.SignIn, want)
	}
}
