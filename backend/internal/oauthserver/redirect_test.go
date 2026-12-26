package oauthserver

import (
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseRedirectURI(t *testing.T) {
	for _, uri := range []string{
		"https://claude.ai/api/mcp/auth_callback",
		"https://claude.ai:8443/callback?from=nimbus",
		"HTTPS://claude.ai/callback",
		"http://localhost/callback", "http://localhost:3118/callback", "http://LOCALHOST:1/",
		"http://127.0.0.1:8080/callback", "http://[::1]:8080/callback",
		"cursor://anysphere.cursor-retrieval/oauth/callback",
		"vscode://vscode.github-authentication/did-authenticate", "vscode-insiders://x/y", "windsurf://x/y",
		"com.example.app:/oauth", "io.home-assistant.app://callback",
	} {
		_, ok := parseRedirectURI(uri)
		assert.True(t, ok, uri)
	}
	for _, uri := range []string{
		"", "/callback", "callback", "//evil.example/x", "https://", "https:///callback", "https:evil",
		// Plain http to another machine: anyone on the way could read the code
		"http://claude.ai/callback", "http://192.168.1.10/callback", "http://0.0.0.0/callback",
		"http://localhost.evil.example/", "http://127.0.0.1.evil.example/", "http://127.0.0.2/callback",
		// Scripts and files, however they are written
		"javascript:alert(1)", "JavaScript:alert(1)", "javascript://claude.ai/%0aalert(1)", " javascript:alert(1)",
		"java\tscript:alert(1)", "java\nscript:alert(1)", "\x01javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>", "vbscript:x", "file:///etc/passwd", "blob:https://claude.ai/x",
		"about:blank", "view-source:https://claude.ai", "myapp://callback",
		// Read differently by a browser than by Go
		"https://claude.ai\\@evil.example/", "https://claude.ai@evil.example/", "https://user:pass@claude.ai/",
		"https://claude.ai/callback#fragment", "https://claude.ai/callback#", "https://cläude.ai/", "https://claude.ai/a b",
		"https://claude.ai%2eevil.example/", "https://claude_ai/", "https://[fe80::1%25en0]/",
		"https://claude.ai/" + strings.Repeat("a", 2048),
	} {
		_, ok := parseRedirectURI(uri)
		assert.False(t, ok, "%q", uri)
	}
}

func TestRedirectAllowed(t *testing.T) {
	registered := []string{
		"https://claude.ai/api/mcp/auth_callback", "http://localhost/callback", "http://127.0.0.1:1234/callback?a=1",
		"http://[::1]/callback", "cursor://auth/callback", "javascript:alert(1)", "http://evil.example/callback",
	}
	for uri, allowed := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback":      true,
		"https://claude.ai/api/mcp/auth_callback/":     false,
		"https://claude.ai/api/mcp/auth_callback?x=1":  false,
		"https://claude.ai/api/mcp":                    false,
		"https://claude.ai:8443/api/mcp/auth_callback": false, // any port is only for this computer
		"https://CLAUDE.ai/api/mcp/auth_callback":      false,
		"https://evil.example/api/mcp/auth_callback":   false,
		"http://localhost/callback":                    true,
		"http://localhost:51234/callback":              true,
		"http://localhost:51234/other":                 false,
		"http://localhost:51234/callback?x=1":          false,
		"http://127.0.0.1:51234/callback":              false, // registered with a query only
		"http://127.0.0.1:51234/callback?a=1":          true,
		"http://[::1]:51234/callback":                  true,
		"https://localhost:51234/callback":             false,
		"http://localhost:51234@evil.example/callback": false,
		"http://localhost:51234.evil.example/callback": false,
		"cursor://auth/callback":                       true,
		"cursor://auth:1/callback":                     false,
		"cursor://auth/other":                          false,
		"javascript:alert(1)":                          false, // registered or not
		"http://evil.example/callback":                 false,
		"":                                             false,
	} {
		assert.Equal(t, allowed, redirectAllowed(registered, uri), "%q", uri)
	}
}

func TestAddQuery(t *testing.T) {
	params := url.Values{"code": {"a&b"}, "iss": {"https://nimbus.test"}}
	assert.Equal(t, "https://claude.ai/cb?code=a%26b&iss=https%3A%2F%2Fnimbus.test", addQuery("https://claude.ai/cb", params))
	assert.Equal(t, "https://claude.ai/cb?x=%2F&code=a%26b&iss=https%3A%2F%2Fnimbus.test", addQuery("https://claude.ai/cb?x=%2F", params))
}

func TestDestination(t *testing.T) {
	assert.Equal(t, target{host: "claude.ai"}, destination("https://claude.ai/api/mcp/auth_callback"))
	assert.Equal(t, target{host: "localhost:3118", local: true}, destination("http://localhost:3118/callback"))
	assert.Equal(t, target{host: "cursor://", local: true}, destination("cursor://auth/callback"))
}

func TestCleanName(t *testing.T) {
	assert.Equal(t, "Claude Code", cleanName("  Claude\n\tCode "))
	assert.Equal(t, "a b", cleanName("a\u202eb"), "right-to-left override")
	assert.Equal(t, "a b", cleanName("a\u200bb"), "zero-width space")
	assert.Equal(t, "", cleanName("\u200b\u2066"))
	assert.Equal(t, 100, len([]rune(cleanName(strings.Repeat("é", 500)))))
}
