package config_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/robpatriot/nommie/internal/config"
)

// ratelimit decides what the value means and which values are malformed.
func TestLoadTrustedProxies(t *testing.T) {
	setBase(t)
	set(t, config.TrustedProxiesVar, "203.0.113.0/24")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.TrustedProxies.Trusts(netip.MustParseAddr("203.0.113.9")) {
		t.Error("an address in the range is not trusted")
	}
	if cfg.TrustedProxies.Trusts(netip.MustParseAddr("10.0.0.1")) {
		t.Error("an address outside the range is trusted")
	}
}

func TestLoadRefusesMalformedTrustedProxies(t *testing.T) {
	setBase(t)
	set(t, config.TrustedProxiesVar, "nonsense")
	_, err := config.Load()
	if err == nil {
		t.Fatal("Load succeeded")
	}
	if !strings.Contains(err.Error(), config.TrustedProxiesVar) {
		t.Errorf("the error does not name %s: %v", config.TrustedProxiesVar, err)
	}
}
