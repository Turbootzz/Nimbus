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

func TestPlex(t *testing.T) {
	impl := registered(t, "plex")
	sessions := `{"MediaContainer":{"size":3,"Metadata":[
		{"title":"Direct play"},
		{"title":"Remux","TranscodeSession":{"videoDecision":"copy","audioDecision":"transcode"}},
		{"title":"Transcode","TranscodeSession":{"videoDecision":"transcode"}}
	]}}`
	auth := func(body *string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Plex answers XML unless JSON is asked for, and the token
			// must not be in the URL
			assert.Equal(t, "application/json", r.Header.Get("Accept"))
			assert.Empty(t, r.URL.RawQuery)
			if r.Header.Get("X-Plex-Token") != "token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, *body)
		}
	}
	libraries := `{"MediaContainer":{"size":2,"Directory":[{"key":"1","type":"movie"},{"key":"2","type":"show"}]}}`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /status/sessions":  auth(&sessions),
		"GET /library/sections": auth(&libraries),
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "token"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"streams": 3, "transcoding": 1, "libraries": 2}, payload.KPIs)

	// Nobody watching: Plex leaves Metadata out
	sessions = `{"MediaContainer":{"size":0}}`
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"streams": 0, "transcoding": 0, "libraries": 2}, payload.KPIs)

	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})), errRejected)
	assertUnreachable(t, impl, "/library/sections")
}
