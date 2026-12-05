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

func TestWud(t *testing.T) {
	impl := registered(t, "wud")
	containers := `[
		{"id":"1","name":"nimbus","updateAvailable":true,"image":{"tag":{"value":"latest"}}},
		{"id":"2","name":"calibre-web","updateAvailable":false},
		{"id":"3","name":"stremio","updateAvailable":true},
		{"id":"4","name":"wud"}
	]`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/containers": func(w http.ResponseWriter, r *http.Request) {
			user, pass, basic := r.BasicAuth()
			switch {
			case r.Header.Get("Authorization") == "Bearer wud_token":
			case basic && user == "admin" && pass == "pw":
			default:
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, containers)
		},
	})
	ctx := context.Background()
	want := map[string]any{"containers": 4, "updates": 2}

	// A personal token goes out as a bearer token
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "wud_token"})
	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, want, payload.KPIs)

	// Basic authentication
	payload, err = impl.Fetch(ctx, newTestConn(server.URL, models.IntegrationCredentials{Username: "admin", Password: "pw"}))
	require.NoError(t, err)
	assert.Equal(t, want, payload.KPIs)

	// Rejected or missing credentials
	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})), errRejected)
	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{})), errRejected)

	assertUnreachable(t, impl, "/api/containers")
}

func TestWud_NoContainers(t *testing.T) {
	impl := registered(t, "wud")
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/containers": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) },
	})
	payload, err := impl.Fetch(context.Background(), newTestConn(server.URL, models.IntegrationCredentials{}))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"containers": 0, "updates": 0}, payload.KPIs)
}
