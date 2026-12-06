package integrations

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// siteWatcherFile answers like SiteWatcher's public /data endpoint with a
// file from testdata: the demo file is a real response with the per-site
// arrays trimmed, the mixed file is that response with states and totals
// edited by hand
func siteWatcherFile(t *testing.T, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "days=1", r.URL.RawQuery)
		assert.Empty(t, r.Header.Get("Authorization"), "a public page needs no credentials")
		http.ServeFile(w, r, "testdata/"+name)
	}
}

// siteWatcherHTML answers like a status page itself
func siteWatcherHTML(w http.ResponseWriter, _ *http.Request) {
	fmt.Fprint(w, "<!doctype html><title>Status</title>")
}

func TestSiteWatcher(t *testing.T) {
	impl := registered(t, "sitewatcher")
	server := fakeApp(t, map[string]http.HandlerFunc{
		// Sites in every state: available, unavailable, paused, no_recent_data
		"GET /homelab/data": siteWatcherFile(t, "sitewatcher_mixed.json"),
		// The public demo, as it answered
		"GET /demo/data": siteWatcherFile(t, "sitewatcher_demo.json"),
		// Pages with the slug "data", at the root and under a sub path:
		// the page itself answers with HTML
		"GET /data":         siteWatcherHTML,
		"GET /data/data":    siteWatcherFile(t, "sitewatcher_demo.json"),
		"GET /sw/data":      siteWatcherHTML,
		"GET /sw/data/data": siteWatcherFile(t, "sitewatcher_mixed.json"),
	})
	ctx := context.Background()
	mixed := map[string]any{"available": 2, "unavailable": 1, "uptime": 87.49}
	demo := map[string]any{"available": 5, "unavailable": 0, "uptime": 99.68}

	for base, want := range map[string]map[string]any{
		"/homelab": mixed,
		// The /data link pasted instead of the page
		"/homelab/data": mixed,
		"/demo":         demo,
		"/data":         demo,
		"/data/data":    demo,
		"/sw/data":      mixed,
		"/sw/data/data": mixed,
	} {
		conn := newTestConn(server.URL+base, models.IntegrationCredentials{})
		require.NoError(t, impl.Test(ctx, conn), base)
		payload, err := impl.Fetch(ctx, conn)
		require.NoError(t, err, base)
		assert.Equal(t, want, payload.KPIs, base)
	}

	assertUnreachable(t, impl, "/data")
}

func TestSiteWatcherNoUptime(t *testing.T) {
	impl := registered(t, "sitewatcher")
	body := ""
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /data": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) },
	})
	conn := newTestConn(server.URL, models.IntegrationCredentials{})

	for name, totals := range map[string]string{
		"no samples":          `{"successful":0,"failed":0,"unknown":0,"sample_count":0,"success_percent":0,"failure_percent":null}`,
		"only unknown":        `{"successful":0,"failed":0,"unknown":3,"sample_count":3,"success_percent":null,"failure_percent":null}`,
		"no samples and null": `{"successful":0,"failed":0,"unknown":0,"sample_count":0,"success_percent":null,"failure_percent":null}`,
	} {
		body = `{"days":1,"timezone":"UTC","totals":` + totals + `,"domains":[
			{"domain":"new.example","current_state":"no_recent_data"},
			{"domain":"old.example","current_state":"paused"}]}`
		payload, err := impl.Fetch(context.Background(), conn)
		require.NoError(t, err, name)
		// No uptime key: the tile shows "-" instead of 0 %
		assert.Equal(t, map[string]any{"available": 0, "unavailable": 0}, payload.KPIs, name)
	}

	// A page without sites
	body = `{"days":1,"timezone":"UTC","totals":{"successful":0,"failed":0,"unknown":0,"sample_count":0,"success_percent":null,"failure_percent":null},"domains":[]}`
	require.NoError(t, impl.Test(context.Background(), conn))
}

func TestSiteWatcherOddResponses(t *testing.T) {
	impl := registered(t, "sitewatcher")
	status, body := http.StatusOK, ""
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /gone/data": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		},
		"GET /gone/data/data": http.NotFound,
	})
	conn := newTestConn(server.URL+"/gone", models.IntegrationCredentials{})
	ctx := context.Background()

	// An unknown or private page
	status, body = http.StatusNotFound, "Not found"
	assert.EqualError(t, impl.Test(ctx, conn), "/data returned status 404")
	status = http.StatusServiceUnavailable
	assert.EqualError(t, impl.Test(ctx, conn), "/data returned status 503")
	// A pasted /data link reports what the link answered, not the second try
	pasted := newTestConn(server.URL+"/gone/data", models.IntegrationCredentials{})
	assert.EqualError(t, impl.Test(ctx, pasted), "/data returned status 503")

	// Broken JSON, a login page or another app's JSON
	status = http.StatusOK
	for _, wrong := range []string{`{"domains":[`, "<html>login</html>", `{"ok":true}`, `{"domains":[]}`, `{"totals":{}}`} {
		body = wrong
		assert.EqualError(t, impl.Test(ctx, conn), "/data returned an unexpected response", wrong)
	}
}
