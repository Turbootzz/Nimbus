package oauthserver

import (
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// appSchemes are the schemes without a dot that known apps open themselves
// with. Others need a dot (com.example.app), as RFC 8252 asks: that keeps out
// javascript:, data:, file: and whatever a browser adds next.
var appSchemes = []string{"cursor", "vscode", "vscode-insiders", "windsurf"}

var hostPattern = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

// parseRedirectURI reads a redirect URI and reports whether Nimbus may send a
// browser to it: https, http to this computer, or an app's own scheme. The
// consent page navigates to it, so this is what keeps scripts out.
func parseRedirectURI(raw string) (*url.URL, bool) {
	if len(raw) > 2048 || strings.ContainsFunc(raw, func(r rune) bool {
		// Browsers drop or rewrite these, so they would read another address
		return r <= ' ' || r > '~' || r == '\\' || r == '#'
	}) {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return nil, false
	}
	switch u.Scheme {
	case "https", "http":
		host := u.Hostname()
		if !hostPattern.MatchString(host) && net.ParseIP(host) == nil {
			return nil, false
		}
		return u, u.Scheme == "https" || isLoopback(host)
	default:
		return u, strings.Contains(u.Scheme, ".") || slices.Contains(appSchemes, u.Scheme)
	}
}

func isLoopback(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

// redirectAllowed reports whether an app may use a redirect URI: exactly one
// it registered. Only the port of http to this computer may differ, because an
// app gets another one each time it starts (RFC 8252, section 7.3).
func redirectAllowed(registered []string, raw string) bool {
	requested, ok := parseRedirectURI(raw)
	if !ok {
		return false
	}
	if slices.Contains(registered, raw) {
		return true
	}
	if requested.Scheme != "http" {
		return false
	}
	return slices.ContainsFunc(registered, func(other string) bool {
		u, ok := parseRedirectURI(other)
		return ok && withoutPort(u) == withoutPort(requested)
	})
}

func withoutPort(u *url.URL) string {
	copied := *u
	copied.Host = u.Hostname()
	return copied.String()
}

// addQuery adds parameters to a redirect URI and leaves the rest of it as is
func addQuery(raw string, params url.Values) string {
	separator := "?"
	if strings.Contains(raw, "?") {
		separator = "&"
	}
	return raw + separator + params.Encode()
}
