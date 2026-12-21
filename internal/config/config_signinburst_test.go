package config_test

import (
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

func TestLoadSignInBurstUnset(t *testing.T) {
	setBase(t)
	set(t, config.SignInBurstVar, "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SignInBurst != 0 {
		t.Errorf("SignInBurst = %d, want 0", cfg.SignInBurst)
	}
}

func TestLoadSignInBurstWholeNumbers(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"1", 1},
		{"40", 40},
		{"300", 300},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			setBase(t)
			set(t, config.SignInBurstVar, c.value)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.SignInBurst != c.want {
				t.Errorf("SignInBurst = %d, want %d", cfg.SignInBurst, c.want)
			}
		})
	}
}

func TestLoadRefusesMalformedSignInBurst(t *testing.T) {
	for _, value := range []string{
		"0", "-1", "abcxyz", "1.5", "+5", " 5", "5 ", "5x", "0x10", "1e3", "99999999999999999999999",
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

func TestLoadNamesEveryMalformedSettingWithSignInBurst(t *testing.T) {
	setBase(t)
	set(t, config.SignInBurstVar, "abcxyz")
	set(t, config.TrustedProxiesVar, "nonsense")
	_, err := config.Load()
	if err == nil {
		t.Fatal("Load succeeded")
	}
	for _, name := range []string{config.SignInBurstVar, config.TrustedProxiesVar} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s: %q", name, err)
		}
	}
}
