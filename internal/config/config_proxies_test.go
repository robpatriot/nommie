package config_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

func TestLoadTrustedProxies(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		trusted []string
		refused []string
	}{
		{
			name:    "unset trusts no proxy",
			value:   "",
			refused: []string{"127.0.0.1", "10.0.0.1", "203.0.113.5"},
		},
		{
			name:    "private trusts private and loopback addresses",
			value:   "private",
			trusted: []string{"127.0.0.1", "10.1.2.3", "192.168.0.9", "::1"},
			refused: []string{"203.0.113.5", "8.8.8.8"},
		},
		{
			name:    "ranges trust exactly those",
			value:   "203.0.113.0/24,198.51.100.7",
			trusted: []string{"203.0.113.9", "198.51.100.7"},
			refused: []string{"203.0.114.9", "198.51.100.8", "10.0.0.1", "127.0.0.1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setBase(t)
			set(t, config.TrustedProxiesVar, c.value)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			for _, a := range c.trusted {
				if !cfg.TrustedProxies.Trusts(netip.MustParseAddr(a)) {
					t.Errorf("%s is not trusted", a)
				}
			}
			for _, a := range c.refused {
				if cfg.TrustedProxies.Trusts(netip.MustParseAddr(a)) {
					t.Errorf("%s is trusted", a)
				}
			}
		})
	}
}

func TestLoadRefusesMalformedTrustedProxies(t *testing.T) {
	for _, value := range []string{"nonsense", "10.0.0.0/33", "10.0.0.1,", "10.0.0.1,,10.0.0.2", "private,10.0.0.1", "300.1.1.1"} {
		t.Run(value, func(t *testing.T) {
			setBase(t)
			set(t, config.TrustedProxiesVar, value)
			_, err := config.Load()
			if err == nil {
				t.Fatalf("Load accepted TRUSTED_PROXIES=%q", value)
			}
			if !strings.Contains(err.Error(), config.TrustedProxiesVar) {
				t.Errorf("the error does not name %s: %v", config.TrustedProxiesVar, err)
			}
		})
	}
}
