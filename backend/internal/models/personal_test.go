package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeTags(t *testing.T) {
	tags, err := NormalizeTags([]string{" #Seguridad ", "ia", "IA", "", "análisis-url", "osint_2"})
	require.NoError(t, err)
	assert.Equal(t, []string{"análisis-url", "ia", "osint_2", "seguridad"}, tags)

	tags, err = NormalizeTags(nil)
	require.NoError(t, err)
	assert.Equal(t, []string{}, tags, "no tags is an empty list, not null")

	for name, bad := range map[string][]string{
		"a space":  {"two words"},
		"a slash":  {"a/b"},
		"too long": {"abcdefghijklmnopqrstuvwxyz12345"},
		"too many": {"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"},
	} {
		_, err := NormalizeTags(bad)
		assert.Error(t, err, name)
	}
}

func TestNormalizeGitHubRepo(t *testing.T) {
	for input, want := range map[string]string{
		"":                                     "",
		"  ":                                   "",
		"Kareadita/Kavita":                     "Kareadita/Kavita",
		"https://github.com/caddyserver/caddy": "caddyserver/caddy",
		"github.com/getwud/wud/":               "getwud/wud",
		"https://github.com/TechnitiumSoftware/DnsServer/releases/tag/v14": "TechnitiumSoftware/DnsServer",
		"https://github.com/smallstep/certificates.git":                    "smallstep/certificates",
	} {
		got, err := NormalizeGitHubRepo(input)
		require.NoError(t, err, input)
		assert.Equal(t, want, got, input)
	}
	for _, bad := range []string{"kavita", "a/b c", "../etc/passwd", "owner/..", "https://gitlab.com", "-bad/name", "owner/repo?x=1"} {
		_, err := NormalizeGitHubRepo(bad)
		assert.Error(t, err, bad)
	}
}

func TestServiceRelease_Derive(t *testing.T) {
	for _, tc := range []struct {
		latest, seen string
		update       bool
	}{
		{"", "", false},
		{"v1", "", false}, // nothing acknowledged yet
		{"v1", "v1", false},
		{"v2", "v1", true},
	} {
		release := ServiceRelease{LatestVersion: tc.latest, SeenVersion: tc.seen}
		release.Derive()
		assert.Equal(t, tc.update, release.UpdateAvailable, "%s/%s", tc.latest, tc.seen)
	}
}

func TestIsValidTileStyle(t *testing.T) {
	for _, style := range []string{"cards", "chips", "list", "icons", "compact", "monitor", "banner", "dock", "pill", "status", "detail", "featured", "table", "actions"} {
		assert.True(t, IsValidTileStyle(style), style)
		// groups.tile_style is VARCHAR(10)
		assert.LessOrEqual(t, len(style), 10, style)
	}
	for _, style := range []string{"", "Cards", "mosaic", "list "} {
		assert.False(t, IsValidTileStyle(style), style)
	}
	assert.Len(t, PersonalTileStyles, 12)
}
