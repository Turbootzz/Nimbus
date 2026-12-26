package utils

import (
	"fmt"
	"net/netip"
	"syscall"
)

// notPublic are the ranges that are reachable from this machine or its network
// but not from the internet, or that carry another address inside them. Next to
// what netip knows (loopback, private, link-local, multicast).
var notPublic = func() []netip.Prefix {
	var prefixes []netip.Prefix
	for _, cidr := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	} {
		prefixes = append(prefixes, netip.MustParsePrefix(cidr))
	}
	return prefixes
}()

// The IPv6 addresses handed out for the internet. Everything outside it is
// special in some way (NAT64, IPv4-compatible, unique local, ...).
var globalIPv6 = netip.MustParsePrefix("2000::/3")

// IsPublicIP reports whether an address is one on the internet
func IsPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap() // ::ffff:127.0.0.1 is 127.0.0.1
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || IsBlockedIP(ip.String()) {
		return false
	}
	if ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range notPublic {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// PublicIPControl is a net.Dialer Control that only connects to addresses on
// the internet, for URLs that strangers choose. Nimbus' other clients allow
// private addresses, because that is where a homelab's apps are. It sees the
// resolved IP, so a name that points to a private address does not get past it.
func PublicIPControl(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBlockedHost, err)
	}
	if !IsPublicIP(target.Addr()) {
		return ErrBlockedHost
	}
	return nil
}
