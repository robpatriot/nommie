package ratelimit

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// ForwardedHeader is the header in which a proxy names the address it
// forwards a request for. Each proxy on the way appends the address it
// received the request from.
const ForwardedHeader = "X-Forwarded-For"

// PrivateProxies is the setting that trusts a proxy on any private address.
const PrivateProxies = "private"

// Proxies says which addresses a proxy may connect from. Only a trusted
// proxy is believed about whose request it forwards: the header is the
// caller's to write, so believing it from anyone would let a caller choose
// the address it is counted under.
//
// The zero value trusts nobody.
type Proxies struct {
	private  bool
	prefixes []netip.Prefix
}

// ParseProxies reads the setting: empty to trust nobody, PrivateProxies, or
// address ranges separated by commas, each an address or an address and a
// prefix length, such as 203.0.113.0/24.
func ParseProxies(value string) (Proxies, error) {
	value = strings.TrimSpace(value)
	switch value {
	case "":
		return Proxies{}, nil
	case PrivateProxies:
		return Proxies{private: true}, nil
	}
	var p Proxies
	for entry := range strings.SplitSeq(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return Proxies{}, errors.New("an entry is empty")
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			addr, addrErr := netip.ParseAddr(entry)
			if addrErr != nil || addr.Zone() != "" {
				return Proxies{}, errors.New("an entry is neither the word private nor an address range")
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		// Addresses are compared as IPv4 where they can be, so a range
		// written as IPv4 inside IPv6 is turned into the IPv4 range it means.
		if addr := prefix.Addr(); addr.Is4In6() {
			const mappedBits = 96
			if prefix.Bits() < mappedBits {
				return Proxies{}, errors.New("a range mixes IPv4 and IPv6 addresses")
			}
			prefix = netip.PrefixFrom(addr.Unmap(), prefix.Bits()-mappedBits)
		}
		p.prefixes = append(p.prefixes, prefix.Masked())
	}
	return p, nil
}

// Trusts reports whether a proxy may connect from addr.
func (p Proxies) Trusts(addr netip.Addr) bool {
	addr = addr.Unmap()
	if p.private && (addr.IsPrivate() || addr.IsLoopback()) {
		return true
	}
	for _, prefix := range p.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ipv6CallerBits is how much of an IPv6 address identifies a caller. A
// network hands a caller a whole /64, within which it may pick any address.
const ipv6CallerBits = 64

// AddressKey returns the key a caller at addr is counted under: an IPv4
// address itself, and the /64 an IPv6 address lies in, so that a caller
// cannot have a fresh count by moving within its own range.
func AddressKey(addr netip.Addr) string {
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		// The length is in range, so this cannot fail.
		prefix, _ := addr.Prefix(ipv6CallerBits)
		return prefix.String()
	}
	return addr.String()
}

// ClientAddr returns the address a request is counted under. remote is the
// address of the connection, as host and port, and forwarded holds the
// values of the request's ForwardedHeader lines.
//
// A connection from a trusted proxy is counted under the address the proxy
// names: the header is read from its end, where the nearest proxy wrote,
// back to the first address that is not itself a trusted proxy. Anything
// before that was written by the caller and is ignored. Any other
// connection is counted under its own address, and ignored reports that it
// carried the header all the same: either a proxy stands in front that is
// not trusted, or the caller forged the header.
func (p Proxies) ClientAddr(remote string, forwarded []string) (addr netip.Addr, ignored bool, err error) {
	addrPort, err := netip.ParseAddrPort(remote)
	if err != nil {
		return netip.Addr{}, false, fmt.Errorf("reading the address of the connection: %w", err)
	}
	addr = addrPort.Addr().Unmap().WithZone("")
	if !p.Trusts(addr) {
		return addr, len(forwarded) > 0, nil
	}
	entries := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(entries) - 1; i >= 0; i-- {
		named, err := netip.ParseAddr(strings.TrimSpace(entries[i]))
		if err != nil {
			// Nothing beyond an entry that is no address can be relied on.
			break
		}
		addr = named.Unmap().WithZone("")
		if !p.Trusts(addr) {
			break
		}
	}
	return addr, false, nil
}
