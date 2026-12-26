package integrations

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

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
	stats := `{
		"indexers":[
			{"indexerId":1,"numberOfQueries":6,"numberOfGrabs":1,"numberOfRssQueries":20,"numberOfAuthQueries":1,"numberOfFailedQueries":0},
			{"indexerId":3,"numberOfQueries":4,"numberOfGrabs":2,"numberOfRssQueries":0,"numberOfAuthQueries":0,"numberOfFailedQueries":4}
		],
		"userAgents":[{"userAgent":"Prowlarr","numberOfQueries":6,"numberOfGrabs":0}],
		"hosts":[{"host":"172.17.0.1","numberOfQueries":6,"numberOfGrabs":1}]
	}`
	server := fakeApp(t, map[string]http.HandlerFunc{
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
		"GET /api/v1/indexerstats": func(w http.ResponseWriter, r *http.Request) {
			since, err := time.Parse(time.RFC3339, r.URL.Query().Get("startDate"))
			assert.NoError(t, err)
			assert.WithinDuration(t, time.Now().Add(-24*time.Hour), since, time.Minute)
			answer(stats)(w, r)
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"indexers": 2, "failing": 1, "queries": 31, "grabs": 3}, payload.KPIs)

	wrong := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "wrong"})
	assert.ErrorIs(t, impl.Test(ctx, wrong), errRejected)
	_, err = impl.Fetch(ctx, wrong)
	assert.ErrorIs(t, err, errRejected)
	assertUnreachable(t, impl, "/api/v1/indexerstatus")

	stats = `{"version":"1.0"}`
	assert.EqualError(t, impl.Test(ctx, conn), "/api/v1/indexerstats returned an unexpected response")
}
