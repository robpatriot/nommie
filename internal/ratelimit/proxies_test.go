package ratelimit_test

import (
	"net/netip"
	"testing"

	"pgregory.net/rapid"

	"github.com/robpatriot/nommie/internal/ratelimit"
)

// fataler is what both *testing.T and *rapid.T offer.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func mustProxies(t fataler, value string) ratelimit.Proxies {
	t.Helper()
	p, err := ratelimit.ParseProxies(value)
	if err != nil {
		t.Fatalf("ParseProxies(%q): %v", value, err)
	}
	return p
}

func TestTrustedProxiesTable(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		trusted []string
		refused []string
	}{
		{
			name:    "unset",
			value:   "",
			refused: []string{"127.0.0.1", "::1", "10.0.0.1", "192.168.1.1", "203.0.113.1", "2001:db8::1"},
		},
		{
			name:    "private",
			value:   "private",
			trusted: []string{"127.0.0.1", "127.9.9.9", "10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", "::1", "fd00::1"},
			refused: []string{"8.8.8.8", "203.0.113.1", "172.32.0.1", "172.15.0.1", "192.169.0.1", "2001:db8::1"},
		},
		{
			name:    "several ranges",
			value:   "203.0.113.0/24,198.51.100.4,2001:db8::/32",
			trusted: []string{"203.0.113.50", "198.51.100.4", "2001:db8::1", "2001:db8:ffff::1"},
			refused: []string{"198.51.100.5", "2001:db9::1", "10.0.0.1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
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

func TestParseProxiesRefusesMalformedValues(t *testing.T) {
	for _, value := range []string{
		"nonsense",
		"10.0.0.0/33",
		"10.0.0.1,",
		"private,10.0.0.1",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := ratelimit.ParseProxies(value); err == nil {
				t.Errorf("ParseProxies(%q) succeeded", value)
			}
		})
	}
}

func TestClientAddr(t *testing.T) {
	const private = "private"
	cases := []struct {
		name        string
		trust       string
		remote      string
		forwarded   []string
		want        string
		wantIgnored bool
	}{
		// Any other connection is counted under its own address.
		{name: "untrusted IPv6 connection carrying the header", trust: private, remote: "[2001:db8::1]:443",
			forwarded: []string{"192.0.2.1"}, want: "2001:db8::1", wantIgnored: true},

		// A trusted connection without a header is the proxy itself.
		{name: "trusted connection without the header", trust: private, remote: "10.0.0.1:80", want: "10.0.0.1"},

		// A trusted connection is counted under the address the header names.
		{name: "a forged private entry before the caller is ignored", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.9.9.9, 203.0.113.5"}, want: "203.0.113.5"},
		{name: "a chain of listed proxies is skipped", trust: "10.0.0.0/8,172.16.0.0/12", remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5, 172.16.0.9, 10.2.2.2"}, want: "203.0.113.5"},

		// When every entry is a trusted proxy, the first one is used.
		{name: "every entry is a trusted proxy", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.0.0.2, 10.0.0.3, 10.0.0.4"}, want: "10.0.0.2"},

		// IPv6.
		{name: "IPv6 caller behind IPv6 proxies", trust: "2001:db8:1::/48", remote: "[2001:db8:1::1]:5000",
			forwarded: []string{"2001:db8:9::9, 2001:db8:2::5, 2001:db8:1::7"}, want: "2001:db8:2::5"},

		// An entry that is not an address ends the reading, and the address
		// after it is used.
		{name: "only an entry that is not an address", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"garbage"}, want: "10.0.0.1"},
		{name: "an entry that is not an address at the end", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5, garbage"}, want: "10.0.0.1"},
		{name: "an address before an entry that is not one is not reached", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6, garbage, 10.0.0.2"}, want: "10.0.0.2"},
		{name: "a port is not an address", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6, 203.0.113.5:4000"}, want: "10.0.0.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := mustProxies(t, c.trust)
			addr, ignored, err := p.ClientAddr(c.remote, c.forwarded)
			if err != nil {
				t.Fatalf("ClientAddr: %v", err)
			}
			if got := addr.String(); got != c.want {
				t.Errorf("address = %s, want %s", got, c.want)
			}
			if ignored != c.wantIgnored {
				t.Errorf("ignored = %v, want %v", ignored, c.wantIgnored)
			}
		})
	}
}

func TestClientAddrRefusesAConnectionWithoutAnAddress(t *testing.T) {
	p := mustProxies(t, "private")
	for _, remote := range []string{"", "garbage", "10.0.0.1"} {
		if _, _, err := p.ClientAddr(remote, nil); err == nil {
			t.Errorf("ClientAddr(%q) succeeded", remote)
		}
	}
}

func genPublicAddr(t *rapid.T, p ratelimit.Proxies, label string) netip.Addr {
	return rapid.Custom(func(t *rapid.T) netip.Addr {
		var b [4]byte
		for i := range b {
			b[i] = rapid.Byte().Draw(t, "octet")
		}
		return netip.AddrFrom4(b)
	}).Filter(func(a netip.Addr) bool { return !p.Trusts(a) && a.IsGlobalUnicast() }).Draw(t, label)
}

func TestAnUntrustedConnectionIsCountedUnderItsOwnAddress(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := mustProxies(t, rapid.SampledFrom([]string{"", "private", "203.0.113.0/24"}).Draw(t, "trust"))
		conn := genPublicAddr(t, p, "connection")
		lines := rapid.SliceOf(rapid.String()).Draw(t, "header")
		addr, ignored, err := p.ClientAddr(netip.AddrPortFrom(conn, 4000).String(), lines)
		if err != nil {
			t.Fatal(err)
		}
		if addr != conn {
			t.Fatalf("address = %s, want the connection's %s", addr, conn)
		}
		if ignored != (len(lines) > 0) {
			t.Fatalf("ignored = %v for %d header lines", ignored, len(lines))
		}
	})
}

func TestTheCallerIsTheFirstUntrustedAddressFromTheEnd(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := mustProxies(t, "private")
		caller := genPublicAddr(t, p, "caller")
		forged := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) string {
			return genPublicAddr(t, p, "forged").String()
		}), 0, 5).Draw(t, "forged")
		proxies := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) string {
			return netip.AddrFrom4([4]byte{10, rapid.Byte().Draw(t, "b"), rapid.Byte().Draw(t, "c"), rapid.Byte().Draw(t, "d")}).String()
		}), 0, 5).Draw(t, "proxies")

		entries := append(append(append([]string{}, forged...), caller.String()), proxies...)
		// Spread the entries over header lines at random points.
		var lines []string
		for _, e := range entries {
			if len(lines) == 0 || rapid.Bool().Draw(t, "newLine") {
				lines = append(lines, e)
			} else {
				lines[len(lines)-1] += ", " + e
			}
		}
		addr, ignored, err := p.ClientAddr("10.0.0.1:80", lines)
		if err != nil {
			t.Fatal(err)
		}
		if addr != caller || ignored {
			t.Fatalf("got %s (ignored %v) from %q, want %s", addr, ignored, lines, caller)
		}
	})
}
