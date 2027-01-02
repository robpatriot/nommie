package ratelimit_test

import (
	"net/http"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

func TestAddressKeyIPv6Property(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var a, b [16]byte
		for i := range a {
			a[i] = rapid.Byte().Draw(t, "a")
		}
		copy(b[:], a[:])
		for i := 8; i < 16; i++ {
			b[i] = rapid.Byte().Draw(t, "low")
		}
		ka := ratelimit.AddressKey(netip.AddrFrom16(a))
		if kb := ratelimit.AddressKey(netip.AddrFrom16(b)); ka != kb {
			t.Fatalf("addresses with one /64 have keys %q and %q", ka, kb)
		}
		// Change one bit of the first 64.
		bit := rapid.IntRange(0, 63).Draw(t, "bit")
		c := a
		c[bit/8] ^= 1 << (7 - bit%8)
		if kc := ratelimit.AddressKey(netip.AddrFrom16(c)); kc == ka {
			t.Fatalf("addresses in different /64s (bit %d) share the key %q", bit, ka)
		}
	})
}

func TestMiddlewareCountsIPv6ByItsSlash64AndIPv4ByAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "")
		status := func(remote string) int { return serve(h, request(remote)).Code }

		if got := status("[2001:db8:1:2::1]:1000"); got != http.StatusNoContent {
			t.Fatalf("first IPv6 caller: %d", got)
		}
		if got := status("[2001:db8:1:2:aaaa::7]:1000"); got != http.StatusTooManyRequests {
			t.Errorf("a second address in the same /64: %d, want 429", got)
		}
		if got := status("[2001:db8:1:3::1]:1000"); got != http.StatusNoContent {
			t.Errorf("an address in another /64: %d, want 204", got)
		}
		if got := status("192.0.2.1:1000"); got != http.StatusNoContent {
			t.Fatalf("first IPv4 caller: %d", got)
		}
		if got := status("192.0.2.2:1000"); got != http.StatusNoContent {
			t.Errorf("an IPv4 neighbour shares a count: %d", got)
		}
		if got := status("192.0.2.1:2000"); got != http.StatusTooManyRequests {
			t.Errorf("the same IPv4 address again: %d, want 429", got)
		}
	})
}

func TestMappedIPv4RangesMeanTheIPv4Range(t *testing.T) {
	cases := []struct {
		value   string
		trusted []string
		refused []string
	}{
		{"::ffff:10.0.0.0/104", []string{"10.0.0.1", "10.255.255.255"}, []string{"11.0.0.1", "9.255.255.255", "192.168.0.1"}},
		{"::ffff:203.0.113.0/120", []string{"203.0.113.9"}, []string{"203.0.114.9", "10.0.0.1"}},
		{"::ffff:0.0.0.0/96", []string{"8.8.8.8", "10.0.0.1"}, nil},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			p := mustProxies(t, c.value)
			for _, a := range c.trusted {
				if !p.Trusts(netip.MustParseAddr(a)) {
					t.Errorf("%s is not trusted under %q", a, c.value)
				}
			}
			for _, a := range c.refused {
				if p.Trusts(netip.MustParseAddr(a)) {
					t.Errorf("%s is trusted under %q", a, c.value)
				}
			}
		})
	}
}

func TestAMappedRangeShorterThan96IsMalformed(t *testing.T) {
	for _, value := range []string{"::ffff:10.0.0.0/95", "::ffff:10.0.0.0/64", "::ffff:0.0.0.0/0", "10.0.0.1,::ffff:10.0.0.0/8"} {
		if _, err := ratelimit.ParseProxies(value); err == nil {
			t.Errorf("ParseProxies(%q) succeeded", value)
		}
	}
}
