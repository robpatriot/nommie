package config_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

func TestLoadSignInBurst(t *testing.T) {
	for value, want := range map[string]int{"": 0, "40": 40} {
		t.Run(value, func(t *testing.T) {
			setBase(t)
			set(t, config.SignInBurstVar, value)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.SignInBurst != want {
				t.Errorf("SignInBurst = %d, want %d", cfg.SignInBurst, want)
			}
		})
	}
}

func TestLoadRefusesMalformedSignInBurst(t *testing.T) {
	for _, value := range []string{
		"0", "+5", "abcxyz", "99999999999999999999999",
	} {
		t.Run(value, func(t *testing.T) {
			setBase(t)
			set(t, config.SignInBurstVar, value)
			cfg, err := config.Load()
			if err == nil {
				t.Fatalf("Load accepted SIGN_IN_BURST=%q: %+v", value, cfg)
			}
			msg := err.Error()
			if !strings.Contains(msg, config.SignInBurstVar) {
				t.Errorf("the error does not name %s: %q", config.SignInBurstVar, msg)
			}
			// Short values may appear in the message by chance; check the
			// distinctive ones.
			if len(value) >= 6 && strings.Contains(msg, value) {
				t.Errorf("the error repeats the value %q: %q", value, msg)
			}
		})
	}
}
