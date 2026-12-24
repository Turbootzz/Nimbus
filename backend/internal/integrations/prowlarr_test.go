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

func TestProwlarr(t *testing.T) {
	impl := registered(t, "prowlarr")
	// Shortened answers of Prowlarr 3.2.1
	answer := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Api-Key") != "key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, body)
		}
	}
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/v1/system/status": answer(`{"appName":"Prowlarr","version":"3.2.1.5871"}`),
		// 9 was turned off after it failed
		"GET /api/v1/indexerstatus": answer(`[
			{"indexerId":3,"disabledTill":"2026-12-24T11:43:38Z","mostRecentFailure":"2026-12-24T11:42:38Z"},
			{"indexerId":9,"disabledTill":"2026-12-24T11:43:38Z","mostRecentFailure":"2026-12-24T11:42:38Z"}
		]`),
		"GET /api/v1/indexer": answer(`[
			{"id":3,"name":"Flaky indexer","enable":true,"fields":[{"name":"baseUrl","value":"http://flaky"}]},
			{"id":9,"name":"Off indexer","enable":false},
			{"id":1,"name":"Stub indexer","enable":true}
		]`),
		"GET /api/v1/indexerstats": answer(`{
			"indexers":[
				{"indexerId":1,"numberOfQueries":6,"numberOfGrabs":1,"numberOfFailedQueries":0},
				{"indexerId":3,"numberOfQueries":4,"numberOfGrabs":2,"numberOfFailedQueries":4}
			],
			"userAgents":[{"userAgent":"Prowlarr","numberOfQueries":6,"numberOfGrabs":0}],
			"hosts":[{"host":"172.17.0.1","numberOfQueries":6,"numberOfGrabs":1}]
		}`),
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"indexers": 2, "failing": 1, "queries": 10, "grabs": 3}, payload.KPIs)

	wrong := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "wrong"})
	assert.ErrorIs(t, impl.Test(ctx, wrong), errRejected)
	_, err = impl.Fetch(ctx, wrong)
	assert.ErrorIs(t, err, errRejected)
	assertUnreachable(t, impl, "/api/v1/system/status")
}
