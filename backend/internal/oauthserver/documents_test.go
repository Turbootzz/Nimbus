package oauthserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"
)

const documentID = "https://app.example.com/oauth/client.json"

// documentHost serves client metadata documents, reached under any host name
type documentHost struct {
	*documents
	clock  time.Time
	hits   atomic.Int32
	handle http.HandlerFunc
}

func newDocumentHost(t *testing.T) *documentHost {
	t.Helper()
	host := &documentHost{clock: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host.hits.Add(1)
		host.handle(w, r)
	}))
	t.Cleanup(server.Close)

	client := newDocumentClient(nil)
	transport := client.Transport.(*http.Transport)
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, server.Listener.Addr().String())
	}
	host.documents = &documents{http: client, now: func() time.Time { return host.clock }, known: map[string]knownDocument{}}
	host.serve(nil)
	return host
}

// serve answers with a valid document, with these fields replaced or removed (nil)
func (h *documentHost) serve(fields map[string]any, headers ...string) {
	document := map[string]any{
		"client_id": documentID, "client_name": "Example App", "redirect_uris": []string{"https://app.example.com/cb"},
		"token_endpoint_auth_method": "none", "logo_uri": "https://app.example.com/logo.png",
	}
	for name, value := range fields {
		if value == nil {
			delete(document, name)
		} else {
			document[name] = value
		}
	}
	h.handle = func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		_ = json.NewEncoder(w).Encode(document)
	}
}

func TestDocuments_Get(t *testing.T) {
	host := newDocumentHost(t)
	app, err := host.get(t.Context(), documentID)
	require.NoError(t, err)
	assert.Equal(t, &client{id: documentID, name: "Example App", host: "app.example.com", redirectURIs: []string{"https://app.example.com/cb"}}, app)
}

func TestDocuments_RefusesBadClientIDs(t *testing.T) {
	host := newDocumentHost(t)
	for _, id := range []string{
		"https://app.example.com", "https://app.example.com/", // a path is needed
		"https://app.example.com/a/../b", "https://app.example.com/./a", "https://app.example.com/a#b", "https://app.example.com/%2e%2e/a",
		"https://user@app.example.com/a", "https://app.example.com\\@evil.example/a", "https://app.example.com/a b",
		"https://ex\u0430mple.com/a", // a Cyrillic a
		"https://[::1]/a", "https:///a", "https://" + strings.Repeat("a", 1100) + ".example.com/a",
	} {
		_, err := host.get(t.Context(), id)
		assert.ErrorIs(t, err, errBadClientID, id)
	}
	assert.Zero(t, host.hits.Load(), "nothing was fetched")
}

func TestDocuments_RefusesBadDocuments(t *testing.T) {
	for name, tt := range map[string]struct {
		fields map[string]any
		handle http.HandlerFunc
		want   error
	}{
		"another client_id":  {fields: map[string]any{"client_id": "https://claude.ai/oauth/client.json"}, want: errBadDocument},
		"no client_id":       {fields: map[string]any{"client_id": nil}, want: errBadDocument},
		"no name":            {fields: map[string]any{"client_name": nil}, want: errBadDocument},
		"invisible name":     {fields: map[string]any{"client_name": "\u200b"}, want: errBadDocument},
		"no redirect_uris":   {fields: map[string]any{"redirect_uris": nil}, want: errBadDocument},
		"with a secret":      {fields: map[string]any{"token_endpoint_auth_method": "client_secret_post"}, want: errBadDocument},
		"with a key":         {fields: map[string]any{"token_endpoint_auth_method": "private_key_jwt"}, want: errBadDocument},
		"too large":          {fields: map[string]any{"client_uri": strings.Repeat("x", maxDocumentBytes)}, want: errBadDocument},
		"not JSON":           {handle: func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") }, want: errBadDocument},
		"not found":          {handle: http.NotFound, want: errDocumentFetch},
		"redirect elsewhere": {handle: func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other.json", http.StatusFound) }, want: errDocumentFetch},
	} {
		t.Run(name, func(t *testing.T) {
			host := newDocumentHost(t)
			host.serve(tt.fields)
			if tt.handle != nil {
				host.handle = tt.handle
			}
			_, err := host.get(t.Context(), documentID)
			assert.ErrorIs(t, err, tt.want)
			assert.EqualValues(t, 1, host.hits.Load(), "a redirect is not followed")

			// A failure is not remembered
			host.serve(nil)
			_, err = host.get(t.Context(), documentID)
			assert.NoError(t, err)
		})
	}
}

func TestDocuments_Cache(t *testing.T) {
	for name, tt := range map[string]struct {
		headers []string
		want    time.Duration
	}{
		"no headers":      {nil, defaultDocumentAge},
		"max-age":         {[]string{"Cache-Control", "public, max-age=600"}, 10 * time.Minute},
		"too short":       {[]string{"Cache-Control", "max-age=0"}, minDocumentAge},
		"too long":        {[]string{"Cache-Control", "max-age=99999999999"}, maxDocumentAge},
		"no-store":        {[]string{"Cache-Control", "no-store, max-age=600"}, minDocumentAge},
		"expires":         {[]string{"Expires", "Sat, 26 Dec 2026 12:30:00 GMT"}, 30 * time.Minute},
		"already expired": {[]string{"Expires", "Sat, 26 Dec 2020 12:30:00 GMT"}, minDocumentAge},
		"max-age wins":    {[]string{"Expires", "Sat, 26 Dec 2026 12:30:00 GMT", "Cache-Control", "max-age=120"}, 2 * time.Minute},
		"nonsense":        {[]string{"Expires", "0", "Cache-Control", "max-age=soon"}, defaultDocumentAge},
	} {
		t.Run(name, func(t *testing.T) {
			host := newDocumentHost(t)
			host.serve(nil, tt.headers...)
			get := func() {
				_, err := host.get(t.Context(), documentID)
				require.NoError(t, err)
			}
			get()
			host.clock = host.clock.Add(tt.want - time.Second)
			get()
			assert.EqualValues(t, 1, host.hits.Load())
			host.clock = host.clock.Add(2 * time.Second)
			get()
			assert.EqualValues(t, 2, host.hits.Load())
		})
	}
}

func TestDocuments_CacheIsBounded(t *testing.T) {
	host := newDocumentHost(t)
	host.handle = func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id": "https://" + r.Host + r.URL.Path, "client_name": "App", "redirect_uris": []string{"https://app.example.com/cb"},
		})
	}
	for i := range maxDocuments + 5 {
		_, err := host.get(t.Context(), fmt.Sprintf("https://app.example.com/%d.json", i))
		require.NoError(t, err)
	}
	assert.LessOrEqual(t, len(host.known), maxDocuments)
}

// fakeDNS is a resolver that gives every name the same address
func fakeDNS(t *testing.T, address string) *net.Resolver {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	ip := net.ParseIP(address)

	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var message dnsmessage.Message
			if message.Unpack(buf[:n]) != nil || len(message.Questions) != 1 {
				continue
			}
			question := message.Questions[0]
			answer := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: question.Name, Class: question.Class, TTL: 1}}
			switch v4 := ip.To4(); {
			case question.Type == dnsmessage.TypeA && v4 != nil:
				answer.Body = &dnsmessage.AResource{A: [4]byte(v4)}
			case question.Type == dnsmessage.TypeAAAA && v4 == nil:
				answer.Body = &dnsmessage.AAAAResource{AAAA: [16]byte(ip)}
			}
			message.Response, message.RecursionAvailable = true, true
			message.Additionals = nil
			if answer.Body != nil {
				message.Answers = []dnsmessage.Resource{answer}
			}
			if packed, err := message.Pack(); err == nil {
				_, _ = conn.WriteTo(packed, from)
			}
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", conn.LocalAddr().String())
	}}
}

// The real client must not reach anything but the internet, whether the
// address is in the client ID or in the DNS of a name an attacker owns.
func TestDocuments_OnlyConnectsToTheInternet(t *testing.T) {
	var hits atomic.Int32
	internal := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer internal.Close()
	u, err := url.Parse(internal.URL)
	require.NoError(t, err)

	fetch := func(resolver *net.Resolver, id string) error {
		d := &documents{http: newDocumentClient(resolver), now: time.Now, known: map[string]knownDocument{}}
		_, err := d.get(t.Context(), id)
		return err
	}

	for _, host := range []string{
		u.Host, "10.0.0.1", "192.168.1.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "0.0.0.0",
	} {
		err := fetch(nil, "https://"+host+"/client.json")
		assert.ErrorIs(t, err, utils.ErrBlockedHost, host)
	}
	for _, address := range []string{
		"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fd00::1", "fe80::1", "64:ff9b::7f00:1",
	} {
		err := fetch(fakeDNS(t, address), "https://app.example.com:"+u.Port()+"/client.json")
		assert.ErrorIs(t, err, utils.ErrBlockedHost, address)
	}
	// Other ways to write 127.0.0.1 end at a resolver, never at the machine
	for _, host := range []string{"localhost", "2130706433", "0x7f000001", "127.1"} {
		assert.Error(t, fetch(fakeDNS(t, "127.0.0.1"), "https://"+host+":"+u.Port()+"/client.json"), host)
	}
	assert.Zero(t, hits.Load())
}
