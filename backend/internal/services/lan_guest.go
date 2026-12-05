package services

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

// Personal fork (docs/PERSONAL.md): a browser on the home network gets a
// read-only session of one designated account without a password. Off
// unless LAN_GUEST_EMAIL and LAN_GUEST_NETWORKS are set.
//
//	LAN_GUEST_EMAIL     the account guests are signed in as (never an admin)
//	LAN_GUEST_NETWORKS  who counts as being at home: 192.168.1.0/24,192.168.50.0/24
//	LAN_GUEST_EXCLUDE   addresses inside those networks that do not: 192.168.1.25
//	LAN_GUEST_PROXIES   reverse proxies whose X-Forwarded-For is believed: 192.168.1.22

// LANGuest decides who is let in as a guest
type LANGuest struct {
	Email    string
	networks []*net.IPNet
	exclude  []*net.IPNet
	proxies  []*net.IPNet
}

// NewLANGuestFromEnv reads the settings; nil without an error means the
// feature is off
func NewLANGuestFromEnv() (*LANGuest, error) {
	return NewLANGuest(os.Getenv("LAN_GUEST_EMAIL"), os.Getenv("LAN_GUEST_NETWORKS"), os.Getenv("LAN_GUEST_EXCLUDE"), os.Getenv("LAN_GUEST_PROXIES"))
}

// NewLANGuest builds the rules from comma-separated lists of addresses and
// CIDR networks. An empty email turns the feature off.
func NewLANGuest(email, networks, exclude, proxies string) (*LANGuest, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, nil
	}
	guest := &LANGuest{Email: email}
	var err error
	if guest.networks, err = parseNetworks(networks); err != nil {
		return nil, fmt.Errorf("LAN_GUEST_NETWORKS: %w", err)
	}
	if len(guest.networks) == 0 {
		return nil, errors.New("LAN_GUEST_NETWORKS is required with LAN_GUEST_EMAIL: name the networks guests come from")
	}
	if guest.exclude, err = parseNetworks(exclude); err != nil {
		return nil, fmt.Errorf("LAN_GUEST_EXCLUDE: %w", err)
	}
	if guest.proxies, err = parseNetworks(proxies); err != nil {
		return nil, fmt.Errorf("LAN_GUEST_PROXIES: %w", err)
	}
	return guest, nil
}

// parseNetworks reads addresses and CIDR networks; one address is a
// network of its own
func parseNetworks(list string) ([]*net.IPNet, error) {
	var networks []*net.IPNet
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(item); err == nil {
			networks = append(networks, network)
			continue
		}
		ip := net.ParseIP(item)
		if ip == nil {
			return nil, fmt.Errorf("%q is not an address or a network like 192.168.1.0/24", item)
		}
		bits := 8 * net.IPv6len
		if v4 := ip.To4(); v4 != nil {
			ip, bits = v4, 8*net.IPv4len
		}
		networks = append(networks, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return networks, nil
}

func inNetworks(ip net.IP, networks []*net.IPNet) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientIP works out who is asking. peer is the address that connected to
// Nimbus; forwardedFor is the X-Forwarded-For header, which is only
// believed when peer is one of the trusted proxies. It then holds the
// chain "client, proxy, proxy": the client is the last address that is not
// a trusted proxy. nil means the client can't be told, and gets no entry.
func (g *LANGuest) ClientIP(peer, forwardedFor string) net.IP {
	peerIP := net.ParseIP(strings.TrimSpace(peer))
	if peerIP == nil {
		return nil
	}
	if !inNetworks(peerIP, g.proxies) {
		// A direct connection: whatever the header says is the caller's own claim
		return peerIP
	}
	hops := strings.Split(forwardedFor, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := net.ParseIP(strings.TrimSpace(hops[i]))
		if hop == nil {
			return nil
		}
		if !inNetworks(hop, g.proxies) {
			return hop
		}
	}
	// Only proxies in the chain: the proxy did not say who it speaks for
	return nil
}

// Allowed reports whether a client is at home
func (g *LANGuest) Allowed(ip net.IP) bool {
	return ip != nil && inNetworks(ip, g.networks) && !inNetworks(ip, g.exclude)
}
