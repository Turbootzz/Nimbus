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

// Answers of Speedtest Tracker 1.15.3
func TestSpeedtestTracker(t *testing.T) {
	impl := registered(t, "speedtest_tracker")
	const (
		completed = `{"id":1,"service":"ookla","ping":19.133,"download":11789062,"upload":113750000,"download_bits":94312496,"upload_bits":910000000,"download_bits_human":"94.31 Mbps","upload_bits_human":"910.00 Mbps","healthy":null,"status":"completed","scheduled":false,"data":[],"created_at":"2026-12-24 10:34:31"}`
		failed    = `{"id":2,"service":"ookla","ping":null,"download":null,"upload":null,"download_bytes":null,"upload_bytes":null,"healthy":null,"status":"failed","scheduled":false,"data":{"type":"log","level":"error","message":"No servers defined"},"created_at":"2026-12-24 11:04:31"}`
		running   = `{"id":3,"service":"ookla","ping":null,"download":null,"upload":null,"download_bytes":null,"upload_bytes":null,"healthy":null,"status":"running","scheduled":false,"data":[],"created_at":"2026-12-24 11:34:31"}`
		skipped   = `{"id":4,"service":"ookla","ping":null,"download":null,"upload":null,"healthy":null,"status":"skipped","scheduled":true,"data":[],"created_at":"2026-12-24 11:44:31"}`
	)
	var body string
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/v1/results": func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("Authorization") {
			case "Bearer 1|read":
				assert.Equal(t, "-created_at", r.URL.Query().Get("sort"))
				assert.Equal(t, "10", r.URL.Query().Get("page[size]"))
				fmt.Fprint(w, body)
			case "Bearer 2|run-only":
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"You do not have permission to view results."}`)
			default:
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"message":"Unauthenticated."}`)
			}
		},
	})
	ctx := context.Background()
	as := func(token string) *Conn { return newTestConn(server.URL, models.IntegrationCredentials{Token: token}) }

	speeds := map[string]any{"download": 94.3, "upload": 910.0, "ping": 19.1}
	for name, test := range map[string]struct {
		results string
		want    map[string]any
	}{
		"completed":                      {completed + "," + failed, speeds},
		"a test is running":              {running + "," + completed, speeds},
		"the last one was skipped":       {skipped + "," + completed, speeds},
		"the last one failed":            {failed + "," + completed, map[string]any{}},
		"failed, and another is running": {running + "," + failed + "," + completed, map[string]any{}},
		"no results yet":                 {"", map[string]any{}},
	} {
		body = `{"data":[` + test.results + `],"links":{},"meta":{}}`
		require.NoError(t, impl.Test(ctx, as("1|read")), name)
		payload, err := impl.Fetch(ctx, as("1|read"))
		require.NoError(t, err, name)
		assert.Equal(t, test.want, payload.KPIs, name)
	}

	assert.ErrorIs(t, impl.Test(ctx, as("wrong")), errRejected)
	assert.ErrorIs(t, impl.Test(ctx, as("2|run-only")), errRejected, "the token needs results:read")
	body = `{"status":"ok"}`
	assert.EqualError(t, impl.Test(ctx, as("1|read")), "/api/v1/results returned an unexpected response")
	assertUnreachable(t, impl, "/api/v1/results")
}
