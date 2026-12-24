package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestConn(baseURL string, creds models.IntegrationCredentials) *Conn {
	return &Conn{BaseURL: baseURL, Creds: creds, Client: http.DefaultClient, State: &State{}}
}

// fakeApp serves one handler per path and fails the test on anything else
func fakeApp(t *testing.T, routes map[string]http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

// registered returns a kind and checks its metadata is usable
func registered(t *testing.T, kind string) Integration {
	t.Helper()
	impl, ok := Get(kind)
	require.True(t, ok, kind)
	meta := impl.Meta()
	assert.NotEmpty(t, meta.Name)
	assert.NotEmpty(t, meta.KPIs)
	assert.NotZero(t, meta.DefaultPort)
	return impl
}

// assertUnreachable checks that Test and Fetch on a host where nothing
// listens name the path and the cause, never the URL
func assertUnreachable(t *testing.T, impl Integration, testPath string) {
	t.Helper()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	conn := newTestConn(closed.URL, models.IntegrationCredentials{APIKey: "key", Token: "token"})

	err := impl.Test(context.Background(), conn)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), testPath+" could not be reached: "), err.Error())
	assert.NotContains(t, err.Error(), closed.URL)

	_, err = impl.Fetch(context.Background(), conn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), " could not be reached: ")
	assert.NotContains(t, err.Error(), closed.URL)
}

func TestDoRequestStatuses(t *testing.T) {
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /unauthorized": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		"GET /forbidden":    func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"GET /reason": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("API Key Incorrect"))
		},
		"GET /broken": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"GET /html":   func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) },
	})
	conn := newTestConn(server.URL, models.IntegrationCredentials{})
	ctx := context.Background()
	var v map[string]any

	assert.ErrorIs(t, getJSON(ctx, conn, "/unauthorized", nil, &v), errRejected)
	assert.ErrorIs(t, getJSON(ctx, conn, "/forbidden", nil, &v), errRejected)
	assert.EqualError(t, getJSON(ctx, conn, "/broken?token=x", nil, &v), "/broken returned status 502", "no query in errors")
	assert.EqualError(t, getJSON(ctx, conn, "/html", nil, &v), "/html returned an unexpected response")

	// A kind can read the reason, the error doesn't show it
	var status *statusError
	err := getJSON(ctx, conn, "/reason", nil, &v)
	assert.ErrorIs(t, err, errRejected)
	assert.EqualError(t, err, errRejected.Error())
	require.ErrorAs(t, err, &status)
	assert.Equal(t, "API Key Incorrect", string(status.body))
}

func TestDoRequestRedirectedPost(t *testing.T) {
	status := http.StatusMovedPermanently
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /api":     func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/sab/api", status) },
		"GET /sab/api":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"POST /sab/api": func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"key":%q}`, r.PostFormValue("apikey")) },
	})
	conn := newTestConn(server.URL, models.IntegrationCredentials{})
	form := url.Values{"apikey": {"key"}}
	var answer struct{ Key string }

	// The form is lost: that is not a wrong key
	err := postForm(context.Background(), conn, "/api", form, &answer)
	assert.EqualError(t, err, "/api redirects: enter the address it redirects to as the URL")

	// A 308 keeps it
	status = http.StatusPermanentRedirect
	require.NoError(t, postForm(context.Background(), conn, "/api", form, &answer))
	assert.Equal(t, "key", answer.Key)
}

func TestWithSessionRelogsOnceWhenRejected(t *testing.T) {
	conn := newTestConn("", models.IntegrationCredentials{})
	logins := 0
	login := func() (string, error) {
		logins++
		return "s" + string(rune('0'+logins)), nil
	}

	var seen []string
	call := func(session string) error {
		seen = append(seen, session)
		if session == "s1" && len(seen) > 1 {
			return errRejected // the stored session expired
		}
		return nil
	}

	require.NoError(t, withSession(conn, "sid", login, call))
	require.NoError(t, withSession(conn, "sid", login, call))
	assert.Equal(t, []string{"s1", "s1", "s2"}, seen, "reused, then renewed once")
	assert.Equal(t, 2, logins)

	// A fresh login that is rejected is not retried
	conn.State.Delete("sid")
	err := withSession(conn, "sid", login, func(string) error { return errRejected })
	assert.ErrorIs(t, err, errRejected)
	assert.Equal(t, 3, logins)

	failing := errors.New("down")
	conn.State.Delete("sid")
	assert.ErrorIs(t, withSession(conn, "sid", func() (string, error) { return "", failing }, call), failing)
}

func TestFormatRateAndPercent(t *testing.T) {
	assert.Equal(t, "0 B/s", formatRate(0))
	assert.Equal(t, "999 B/s", formatRate(999))
	assert.Equal(t, "1.5 KB/s", formatRate(1500))
	assert.Equal(t, "12.3 MB/s", formatRate(12_345_678))
	assert.Equal(t, "250 MB/s", formatRate(250_000_000))
	assert.Equal(t, "3.0 GB/s", formatRate(3_000_000_000))
	assert.Equal(t, "1.0 MB/s", formatRate(999_950), "rounds up into the next unit")
	assert.Equal(t, "1.0 GB/s", formatRate(999_999_999))
	assert.Equal(t, "2.0 TB/s", formatRate(2_000_000_000_000))
	assert.Equal(t, "3.8 MB", formatBytes(3_842_530))
	assert.Equal(t, "2000 TB", formatBytes(2_000_000_000_000_000), "no unit above TB")
	assert.Equal(t, 0, percent(5, 0))
	assert.Equal(t, 33, percent(1, 3))
}

func TestDoRequestTimeoutWhileReading(t *testing.T) {
	release := make(chan struct{})
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /slow": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"a":1},`))
			w.(http.Flusher).Flush()
			<-release // never finishes the list in time
		},
	})
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := eachJSON(ctx, newTestConn(server.URL, models.IntegrationCredentials{}), "/slow", nil, func(map[string]int) {})
	assert.EqualError(t, err, "/slow took too long to answer")
}

func TestDoRequestTransportErrors(t *testing.T) {
	ctx := context.Background()
	var v map[string]any

	// Nothing listens: the cause stays, the URL goes
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	err := getJSON(ctx, newTestConn(closed.URL, models.IntegrationCredentials{}), "/api/status", nil, &v)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "/api/status could not be reached: "), err.Error())
	assert.Contains(t, err.Error(), "connection refused")
	assert.NotContains(t, err.Error(), closed.URL)

	// A self-signed certificate says so, so the user knows to turn off TLS verification
	tlsServer := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(tlsServer.Close)
	err = getJSON(ctx, newTestConn(tlsServer.URL, models.IntegrationCredentials{}), "/api/status", nil, &v)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "certificate")
	assert.NotContains(t, err.Error(), tlsServer.URL)

	// No answer before the deadline
	release := make(chan struct{})
	slow := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/status": func(w http.ResponseWriter, r *http.Request) { <-release },
	})
	defer close(release)
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	err = getJSON(short, newTestConn(slow.URL, models.IntegrationCredentials{}), "/api/status", nil, &v)
	assert.EqualError(t, err, "/api/status took too long to answer")
}
