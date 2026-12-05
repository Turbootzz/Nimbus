package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAcceptedCodes(t *testing.T) {
	ranges, err := ParseAcceptedCodes(" 200-399, 401 ")
	require.NoError(t, err)
	assert.Equal(t, []StatusCodeRange{{200, 399}, {401, 401}}, ranges)

	ranges, err = ParseAcceptedCodes("")
	require.NoError(t, err)
	assert.Nil(t, ranges)

	for _, bad := range []string{"abc", "99", "600", "300-200", "200-", "-200", "200,,401", "200-300-400"} {
		_, err := ParseAcceptedCodes(bad)
		assert.Error(t, err, bad)
	}
}

func TestStatusAccepted(t *testing.T) {
	// Without a list: the upstream rule
	assert.True(t, StatusAccepted(nil, 200))
	assert.True(t, StatusAccepted(nil, 302))
	assert.False(t, StatusAccepted(nil, 401))
	assert.False(t, StatusAccepted(nil, 199))

	ranges := []StatusCodeRange{{200, 299}, {401, 401}}
	assert.True(t, StatusAccepted(ranges, 401))
	assert.True(t, StatusAccepted(ranges, 204))
	assert.False(t, StatusAccepted(ranges, 302), "a list replaces the default, it does not add to it")
	assert.False(t, StatusAccepted(ranges, 500))
}

func TestSplitDNSTarget(t *testing.T) {
	cases := map[string][2]string{
		"nimbus.home.arpa@192.168.1.20":      {"nimbus.home.arpa", "192.168.1.20:53"},
		"nimbus.home.arpa@192.168.1.20:5353": {"nimbus.home.arpa", "192.168.1.20:5353"},
		"example.com@dns.lan":                {"example.com", "dns.lan:53"},
		"example.com@fd00::1":                {"example.com", "[fd00::1]:53"},
		"example.com@[fd00::1]:5353":         {"example.com", "[fd00::1]:5353"},
	}
	for target, want := range cases {
		name, server, err := SplitDNSTarget(target)
		require.NoError(t, err, target)
		assert.Equal(t, want, [2]string{name, server}, target)
	}
	for _, bad := range []string{"", "example.com", "@192.168.1.20", "example.com@", "http://x@1.1.1.1", "a b@1.1.1.1", "x@1.1.1.1:0", "x@1.1.1.1:99999"} {
		_, _, err := SplitDNSTarget(bad)
		assert.Error(t, err, bad)
	}
}

func TestValidateTCPTarget(t *testing.T) {
	for _, good := range []string{"192.168.1.75:47989", "nas.lan:22", "[fd00::1]:443"} {
		assert.NoError(t, ValidateTCPTarget(good), good)
	}
	for _, bad := range []string{"", "nas.lan", ":22", "nas.lan:0", "nas.lan:70000", "nas.lan:ssh", "http://nas.lan:80"} {
		assert.Error(t, ValidateTCPTarget(bad), bad)
	}
}

func TestServiceCheck_Due(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	in := func(d time.Duration) *time.Time { at := now.Add(d); return &at }

	var none *ServiceCheck
	assert.True(t, none.Due(now), "no settings: every cycle")
	assert.False(t, none.InMaintenance(now))
	assert.False(t, none.CertExpiring(now))

	assert.True(t, (&ServiceCheck{}).Due(now))
	assert.True(t, (&ServiceCheck{IntervalSeconds: 1800}).Due(now), "never checked")
	assert.False(t, (&ServiceCheck{IntervalSeconds: 1800, LastCheckedAt: ago(10 * time.Minute)}).Due(now))
	assert.True(t, (&ServiceCheck{IntervalSeconds: 1800, LastCheckedAt: ago(30 * time.Minute)}).Due(now))
	assert.True(t, (&ServiceCheck{IntervalSeconds: 1800, LastCheckedAt: ago(30*time.Minute - 3*time.Second)}).Due(now), "within the slack")
	assert.True(t, (&ServiceCheck{LastCheckedAt: ago(time.Second)}).Due(now), "interval 0 follows the server")

	// Maintenance wins over everything, until it ends
	assert.False(t, (&ServiceCheck{MaintenanceUntil: in(time.Minute)}).Due(now))
	assert.True(t, (&ServiceCheck{MaintenanceUntil: ago(time.Minute)}).Due(now))

	assert.True(t, (&ServiceCheck{CertExpiresAt: in(14 * 24 * time.Hour)}).CertExpiring(now))
	assert.True(t, (&ServiceCheck{CertExpiresAt: ago(time.Hour)}).CertExpiring(now), "already expired")
	assert.False(t, (&ServiceCheck{CertExpiresAt: in(16 * 24 * time.Hour)}).CertExpiring(now))
}

func TestServiceCheckRequest_Normalize(t *testing.T) {
	req := ServiceCheckRequest{CheckType: " HTTP ", CheckTarget: "ignored:1", AcceptedCodes: "200-399, 401", IntervalSeconds: 1800}
	require.NoError(t, req.Normalize())
	assert.Equal(t, ServiceCheckRequest{CheckType: "http", AcceptedCodes: "200-399,401", IntervalSeconds: 1800}, req)

	req = ServiceCheckRequest{CheckType: "tcp", CheckTarget: " 192.168.1.75:47989 ", AcceptedCodes: "401"}
	require.NoError(t, req.Normalize())
	assert.Equal(t, ServiceCheckRequest{CheckType: "tcp", CheckTarget: "192.168.1.75:47989"}, req)

	req = ServiceCheckRequest{}
	require.NoError(t, req.Normalize())
	assert.Equal(t, "http", req.CheckType)

	for name, bad := range map[string]ServiceCheckRequest{
		"unknown type":       {CheckType: "icmp"},
		"tcp without port":   {CheckType: "tcp", CheckTarget: "nas.lan"},
		"dns without server": {CheckType: "dns", CheckTarget: "nimbus.home.arpa"},
		"bad codes":          {CheckType: "http", AcceptedCodes: "ok"},
		"interval too short": {IntervalSeconds: 5},
		"interval too long":  {IntervalSeconds: MaxCheckInterval + 1},
		"negative interval":  {IntervalSeconds: -1},
	} {
		assert.Error(t, bad.Normalize(), name)
	}
}
