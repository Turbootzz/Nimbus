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

// What Traefik 3.8.3 answers; 2.11 has no certificates section
const traefikOverview = `{"http":{"routers":{"total":5,"warnings":0,"errors":1},"services":{"total":4,"warnings":0,"errors":0},"middlewares":{"total":3,"warnings":0,"errors":0}},"tcp":{"routers":{"total":1,"warnings":0,"errors":0},"services":{"total":1,"warnings":0,"errors":1},"middlewares":{"total":0,"warnings":0,"errors":0}},"udp":{"routers":{"total":1,"warnings":0,"errors":0},"services":{"total":1,"warnings":0,"errors":0}},"certificates":{"total":2,"warnings":0,"errors":1},"features":{"tracing":"","metrics":"","accessLog":false},"providers":["File"]}`

func TestTraefik(t *testing.T) {
	impl := registered(t, "traefik")
	ctx := context.Background()
	want := map[string]any{"routers": 7, "services": 6, "middlewares": 3, "errors": 2}

	// Behind a basicAuth middleware
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/overview": func(w http.ResponseWriter, r *http.Request) {
			if user, password, _ := r.BasicAuth(); user != "admin" || password != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, "401 Unauthorized")
				return
			}
			fmt.Fprint(w, traefikOverview)
		},
	})
	conn := newTestConn(server.URL, models.IntegrationCredentials{Username: "admin", Password: "secret"})
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, want, payload.KPIs, "all protocols together")
	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Username: "admin", Password: "x"})), errRejected)
	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{})), errRejected)
	assertUnreachable(t, impl, "/api/overview")

	// Open API (api.insecure): no credentials are sent
	open := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/overview": func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.Header.Get("Authorization"))
			fmt.Fprint(w, traefikOverview)
		},
	})
	payload, err = impl.Fetch(ctx, newTestConn(open.URL, models.IntegrationCredentials{}))
	require.NoError(t, err)
	assert.Equal(t, want, payload.KPIs)

	// JSON of another app is an error, not zeros
	other := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/overview": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"status":"ok"}`) },
	})
	assert.EqualError(t, impl.Test(ctx, newTestConn(other.URL, models.IntegrationCredentials{})), "/api/overview returned an unexpected response")
}
