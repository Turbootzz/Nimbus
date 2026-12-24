package integrations

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sabnzbdConn is a connection to a SABnzbd that answers the queue call
func sabnzbdConn(t *testing.T, status int, body string) *Conn {
	t.Helper()
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /api": func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.URL.RawQuery, "the key must not be in the URL")
			assert.Equal(t, "queue", r.PostFormValue("mode"))
			assert.Equal(t, "json", r.PostFormValue("output"))
			assert.Equal(t, "key", r.PostFormValue("apikey"))
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		},
	})
	return newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})
}

func TestSabnzbd(t *testing.T) {
	impl := registered(t, "sabnzbd")
	ctx := context.Background()

	// Shortened answers of SABnzbd 5.2.0
	conn := sabnzbdConn(t, http.StatusOK, `{"queue":{"version":"5.2.0","paused":false,"kbpersec":"472.85","speed":"472 K","mbleft":"274.60",
		"sizeleft":"274.6 MB","noofslots_total":2,"noofslots":3,"status":"Downloading","timeleft":"0:09:54","slots":[{"index":0,"filename":"example"}]}}`)
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"queued": 3, "download": "484 KB/s", "remaining": "274.6 MB", "time_left": "0:09:54"}, payload.KPIs)

	// Paused: 0:00:00 is not the time left of a full queue
	payload, err = impl.Fetch(ctx, sabnzbdConn(t, http.StatusOK, `{"queue":{"paused":true,"kbpersec":"0.00","sizeleft":"2.7 MB",
		"noofslots_total":0,"noofslots":2,"status":"Paused","timeleft":"0:00:00","slots":[]}}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"queued": 2, "download": "0 B/s", "remaining": "2.7 MB"}, payload.KPIs)

	assertUnreachable(t, impl, "/api")
}

func TestSabnzbdErrors(t *testing.T) {
	impl := registered(t, "sabnzbd")
	ctx := context.Background()
	const unexpected = "/api returned an unexpected response"
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"wrong key", http.StatusForbidden, "API Key Incorrect", errRejected.Error()},
		{"host name not allowed", http.StatusForbidden, "Access denied - Hostname verification failed: https://sabnzbd.org/hostname-check",
			"the host name in the URL was refused: add it to host_whitelist in SABnzbd (Config, Special)"},
		{"address not allowed", http.StatusForbidden, "External internet access denied - https://sabnzbd.org/access-denied",
			"the address of the Nimbus server was refused: add its network to local_ranges in SABnzbd (Config, Special)"},
		{"another error", http.StatusOK, `{"status":false,"error":"not implemented"}`, unexpected},
		{"another app", http.StatusOK, `{"version":"1.0"}`, unexpected},
		{"HTML", http.StatusOK, "<html>", unexpected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := sabnzbdConn(t, tc.status, tc.body)
			testErr := impl.Test(ctx, conn)
			assert.EqualError(t, testErr, tc.want)
			assert.Equal(t, tc.want == errRejected.Error(), errors.Is(testErr, errRejected))
			_, err := impl.Fetch(ctx, conn)
			assert.EqualError(t, err, tc.want)
		})
	}
}
