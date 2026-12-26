package utils

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPublicIPControl(t *testing.T) {
	for _, address := range []string{
		"93.184.215.14:443", "1.1.1.1:443", "[2606:4700:4700::1111]:443",
		"[::ffff:93.184.215.14]:443", // the same as the first
	} {
		assert.NoError(t, PublicIPControl("tcp", address, nil), address)
	}
	for _, address := range []string{
		"127.0.0.1:443", "127.8.8.8:443", "0.0.0.0:443", "0.1.2.3:443",
		"10.0.0.1:443", "172.16.0.1:443", "172.31.255.255:443", "192.168.1.1:443",
		"100.64.0.1:443", // carrier-grade NAT, also Tailscale
		"169.254.169.254:443", "169.254.1.1:443",
		"192.0.2.1:443", "198.18.0.1:443", "198.51.100.1:443", "203.0.113.1:443",
		"224.0.0.1:443", "240.0.0.1:443", "255.255.255.255:443",
		"[::1]:443", "[::]:443", "[fe80::1]:443", "[fe80::1%en0]:443", "[fd00::1]:443", "[ff02::1]:443",
		// An IPv4 address inside an IPv6 one
		"[::ffff:127.0.0.1]:443", "[::ffff:192.168.1.1]:443", "[::ffff:169.254.169.254]:443",
		"[::127.0.0.1]:443", "[64:ff9b::7f00:1]:443", "[64:ff9b:1::a00:1]:443", "[2002:7f00:1::1]:443", "[2001:0:7f00:1::1]:443",
		"[2001:db8::1]:443",
		"example.com:443", "", // not an address: nothing to check it by
	} {
		assert.ErrorIs(t, PublicIPControl("tcp", address, nil), ErrBlockedHost, address)
	}
	assert.False(t, IsPublicIP(netip.Addr{}))
}
