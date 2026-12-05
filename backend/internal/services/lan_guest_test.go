package services

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLANGuest_OffAndMisconfigured(t *testing.T) {
	guest, err := NewLANGuest("", "192.168.1.0/24", "", "")
	require.NoError(t, err)
	assert.Nil(t, guest, "no email: off")

	_, err = NewLANGuest("guest@home.arpa", "", "", "")
	assert.ErrorContains(t, err, "LAN_GUEST_NETWORKS is required")
	_, err = NewLANGuest("guest@home.arpa", "home", "", "")
	assert.ErrorContains(t, err, "LAN_GUEST_NETWORKS")
	_, err = NewLANGuest("guest@home.arpa", "192.168.1.0/24", "192.168.1.300", "")
	assert.ErrorContains(t, err, "LAN_GUEST_EXCLUDE")
	_, err = NewLANGuest("guest@home.arpa", "192.168.1.0/24", "", "caddy")
	assert.ErrorContains(t, err, "LAN_GUEST_PROXIES")
}

// The homelab of docs/PERSONAL.md: Caddy on .22 in front, Tailscale
// traffic arriving from .25
func TestLANGuest_ClientIPAndAllowed(t *testing.T) {
	guest, err := NewLANGuest(" guest@home.arpa ", "192.168.1.0/24, 192.168.50.0/24", "192.168.1.25", "192.168.1.22")
	require.NoError(t, err)
	assert.Equal(t, "guest@home.arpa", guest.Email)

	cases := []struct {
		name         string
		peer         string
		forwardedFor string
		client       string // "" when it can't be told
		allowed      bool
	}{
		{"through Caddy from the LAN", "192.168.1.22", "192.168.1.50, 192.168.1.22", "192.168.1.50", true},
		{"through Caddy from the other LAN", "192.168.1.22", "192.168.50.10, 192.168.1.22", "192.168.50.10", true},
		{"through Caddy from Tailscale", "192.168.1.22", "192.168.1.25, 192.168.1.22", "192.168.1.25", false},
		{"through Caddy from outside", "192.168.1.22", "203.0.113.9, 192.168.1.22", "203.0.113.9", false},
		{"direct from the LAN", "192.168.1.50", "", "192.168.1.50", true},
		{"direct, with a forged header", "203.0.113.9", "192.168.1.50", "203.0.113.9", false},
		{"direct from the LAN, header ignored", "192.168.1.50", "10.0.0.1", "192.168.1.50", true},
		{"a forged first hop does not count", "192.168.1.22", "192.168.1.50, 203.0.113.9, 192.168.1.22", "203.0.113.9", false},
		{"Caddy without a header", "192.168.1.22", "", "", false},
		{"Caddy naming only itself", "192.168.1.22", "192.168.1.22", "", false},
		{"garbage in the chain", "192.168.1.22", "192.168.1.50, nonsense, 192.168.1.22", "", false},
		{"no peer", "", "192.168.1.50", "", false},
		{"IPv6 loopback is not home", "::1", "", "::1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := guest.ClientIP(tc.peer, tc.forwardedFor)
			if tc.client == "" {
				assert.Nil(t, client)
			} else {
				require.NotNil(t, client)
				assert.True(t, client.Equal(net.ParseIP(tc.client)), client.String())
			}
			assert.Equal(t, tc.allowed, guest.Allowed(client))
		})
	}
}
