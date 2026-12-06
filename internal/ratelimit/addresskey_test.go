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

func TestAddressKeyOfIPv4IsPerAddress(t *testing.T) {
	a := ratelimit.AddressKey(netip.MustParseAddr("192.0.2.1"))
	if a == "" {
		t.Fatal("empty key")
	}
	if again := ratelimit.AddressKey(netip.MustParseAddr("192.0.2.1")); again != a {
		t.Errorf("one address has two keys: %q, %q", a, again)
	}
	for _, other := range []string{"192.0.2.2", "192.0.2.0", "192.0.2.255", "192.0.3.1", "193.0.2.1"} {
		if ratelimit.AddressKey(netip.MustParseAddr(other)) == a {
			t.Errorf("192.0.2.1 and %s share a key", other)
		}
	}
}

func TestAddressKeyOfIPv6IsPerSlash64(t *testing.T) {
	key := func(s string) string { return ratelimit.AddressKey(netip.MustParseAddr(s)) }
	base := key("2001:db8:1:2::1")
	for _, same := range []string{"2001:db8:1:2::2", "2001:db8:1:2:ffff:ffff:ffff:ffff", "2001:db8:1:2::", "2001:db8:1:2:1234:5678:9abc:def0"} {
		if key(same) != base {
			t.Errorf("%s is not counted with 2001:db8:1:2::1, though both are in one /64", same)
		}
	}
	for _, other := range []string{"2001:db8:1:3::1", "2001:db8:1:1:ffff:ffff:ffff:ffff", "2001:db8:2:2::1", "2001:db9:1:2::1", "fd00:db8:1:2::1"} {
		if key(other) == base {
			t.Errorf("%s shares a key with 2001:db8:1:2::1, though they are in different /64s", other)
		}
	}
	if key("2001:db8:1:2::1") == ratelimit.AddressKey(netip.MustParseAddr("192.0.2.1")) {
		t.Error("an IPv6 /64 and an IPv4 address share a key")
	}
}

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

func TestMiddlewareCountsForwardedIPv6ByItsSlash64(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := newByAddress(t, ratelimit.Limit{Burst: 1, Every: time.Hour}, "private")
		status := func(forwarded string) int { return serve(h, request("10.0.0.1:80", forwarded)).Code }
		if got := status("2001:db8:1:2::1"); got != http.StatusNoContent {
			t.Fatalf("first: %d", got)
		}
		if got := status("2001:db8:1:2::99"); got != http.StatusTooManyRequests {
			t.Errorf("same /64: %d, want 429", got)
		}
		if got := status("2001:db8:1:4::1"); got != http.StatusNoContent {
			t.Errorf("other /64: %d, want 204", got)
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
