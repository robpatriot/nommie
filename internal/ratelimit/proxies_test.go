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
			name:    "one address",
			value:   "203.0.113.7",
			trusted: []string{"203.0.113.7"},
			refused: []string{"203.0.113.6", "203.0.113.8", "10.0.0.1", "127.0.0.1"},
		},
		{
			name:    "a range",
			value:   "203.0.113.0/24",
			trusted: []string{"203.0.113.0", "203.0.113.128", "203.0.113.255"},
			refused: []string{"203.0.112.255", "203.0.114.0", "10.0.0.1", "127.0.0.1"},
		},
		{
			name:    "several ranges",
			value:   "203.0.113.0/24,198.51.100.4,2001:db8::/32",
			trusted: []string{"203.0.113.50", "198.51.100.4", "2001:db8::1", "2001:db8:ffff::1"},
			refused: []string{"198.51.100.5", "2001:db9::1", "10.0.0.1"},
		},
		{
			name:    "an IPv6 address",
			value:   "2001:db8::5",
			trusted: []string{"2001:db8::5"},
			refused: []string{"2001:db8::6", "::1"},
		},
		{
			name:    "a prefix of one address",
			value:   "198.51.100.4/32",
			trusted: []string{"198.51.100.4"},
			refused: []string{"198.51.100.5"},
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

func TestTheZeroValueTrustsNobody(t *testing.T) {
	var p ratelimit.Proxies
	for _, a := range []string{"127.0.0.1", "10.0.0.1", "::1", "203.0.113.1"} {
		if p.Trusts(netip.MustParseAddr(a)) {
			t.Errorf("the zero value trusts %s", a)
		}
	}
}

func TestParseProxiesRefusesMalformedValues(t *testing.T) {
	for _, value := range []string{
		"nonsense",
		"10.0.0.0/33",
		"10.0.0.0/-1",
		"10.0.0.0/",
		"10.0.0.256",
		"2001:db8::/129",
		"10.0.0.1,",
		",10.0.0.1",
		"10.0.0.1,,10.0.0.2",
		"10.0.0.1,nonsense",
		"private,10.0.0.1",
		"10.0.0.1,private",
		"private,private",
		"10.0.0.0/8/8",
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
		{name: "untrusted connection without the header", trust: "", remote: "198.51.100.9:5000", want: "198.51.100.9"},
		{name: "untrusted connection carrying the header", trust: "", remote: "198.51.100.9:5000",
			forwarded: []string{"203.0.113.1"}, want: "198.51.100.9", wantIgnored: true},
		{name: "untrusted connection with several header lines", trust: "", remote: "198.51.100.9:5000",
			forwarded: []string{"203.0.113.1", "203.0.113.2, 203.0.113.3"}, want: "198.51.100.9", wantIgnored: true},
		{name: "private connection but nobody trusted", trust: "", remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.1"}, want: "10.0.0.1", wantIgnored: true},
		{name: "public connection under private", trust: private, remote: "198.51.100.9:5000",
			forwarded: []string{"203.0.113.1"}, want: "198.51.100.9", wantIgnored: true},
		{name: "range that does not contain the connection", trust: "203.0.113.0/24", remote: "198.51.100.9:5000",
			forwarded: []string{"192.0.2.1"}, want: "198.51.100.9", wantIgnored: true},
		{name: "untrusted IPv6 connection carrying the header", trust: private, remote: "[2001:db8::1]:443",
			forwarded: []string{"192.0.2.1"}, want: "2001:db8::1", wantIgnored: true},

		// A trusted connection without a header is the proxy itself.
		{name: "trusted connection without the header", trust: private, remote: "10.0.0.1:80", want: "10.0.0.1"},

		// A trusted connection is counted under the address the header names.
		{name: "trusted connection naming one caller", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5"}, want: "203.0.113.5"},
		{name: "loopback proxy", trust: private, remote: "127.0.0.1:80",
			forwarded: []string{"203.0.113.5"}, want: "203.0.113.5"},
		{name: "listed proxy", trust: "198.51.100.9", remote: "198.51.100.9:5000",
			forwarded: []string{"203.0.113.5"}, want: "203.0.113.5"},
		{name: "forged entries before the caller are ignored", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6, 7.7.7.7, 203.0.113.5"}, want: "203.0.113.5"},
		{name: "a forged private entry before the caller is ignored", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.9.9.9, 203.0.113.5"}, want: "203.0.113.5"},
		{name: "a chain of trusted proxies is skipped", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6, 203.0.113.5, 10.0.0.2, 10.0.0.3"}, want: "203.0.113.5"},
		{name: "a chain of listed proxies is skipped", trust: "10.0.0.0/8,172.16.0.0/12", remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5, 172.16.0.9, 10.2.2.2"}, want: "203.0.113.5"},
		{name: "several header lines read as one list", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6", "203.0.113.5", "10.0.0.2"}, want: "203.0.113.5"},
		{name: "the chain continues across lines", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"6.6.6.6, 203.0.113.5, 10.0.0.2", "10.0.0.3"}, want: "203.0.113.5"},
		{name: "the last line is read first", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5", "198.51.100.7"}, want: "198.51.100.7"},
		{name: "spaces around entries", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"  6.6.6.6 ,   203.0.113.5  "}, want: "203.0.113.5"},

		// When every entry is a trusted proxy, the first one is used.
		{name: "every entry is a trusted proxy", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.0.0.2, 10.0.0.3, 10.0.0.4"}, want: "10.0.0.2"},
		{name: "every entry over several lines is a trusted proxy", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.0.0.2", "10.0.0.3, 127.0.0.5"}, want: "10.0.0.2"},
		{name: "a single entry that is a trusted proxy", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"10.0.0.9"}, want: "10.0.0.9"},

		// IPv6.
		{name: "IPv6 proxy and IPv6 caller", trust: private, remote: "[::1]:5000",
			forwarded: []string{"2001:db8::5"}, want: "2001:db8::5"},
		{name: "IPv6 caller behind IPv6 proxies", trust: "2001:db8:1::/48", remote: "[2001:db8:1::1]:5000",
			forwarded: []string{"2001:db8:9::9, 2001:db8:2::5, 2001:db8:1::7"}, want: "2001:db8:2::5"},
		{name: "IPv4 caller behind an IPv6 proxy", trust: private, remote: "[fd00::1]:5000",
			forwarded: []string{"203.0.113.5"}, want: "203.0.113.5"},
		{name: "IPv6 connection without the header", trust: "", remote: "[2001:db8::1]:443", want: "2001:db8::1"},

		// An entry that is not an address ends the reading, and the address
		// after it is used.
		{name: "only an entry that is not an address", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"garbage"}, want: "10.0.0.1"},
		{name: "an empty header value", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{""}, want: "10.0.0.1"},
		{name: "an entry that is not an address at the end", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"203.0.113.5, garbage"}, want: "10.0.0.1"},
		{name: "an entry that is not an address before the caller", trust: private, remote: "10.0.0.1:80",
			forwarded: []string{"garbage, 203.0.113.5"}, want: "203.0.113.5"},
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
