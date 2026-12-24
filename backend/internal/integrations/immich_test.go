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

// Answers of Immich 4.0.1
func TestImmich(t *testing.T) {
	impl := registered(t, "immich")
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/server/statistics": func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("X-Api-Key") {
			case "key":
				fmt.Fprint(w, `{"photos":2,"videos":1,"usage":3842530,"usagePhotos":3542506,"usageVideos":300024,"usageByUser":[{"userId":"4c186bdd-2acd-4630-b4a9-cd0e507d48cd","userName":"Admin","photos":1,"videos":1,"usage":1741127,"usagePhotos":1441103,"usageVideos":300024,"quotaSizeInBytes":null},{"userId":"263ea13c-a854-44cc-bc94-fa21ee0b4802","userName":"User","photos":1,"videos":0,"usage":2101403,"usagePhotos":2101403,"usageVideos":0,"quotaSizeInBytes":null}]}`)
			case "other-permission":
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"Missing required permission: server.statistics"}`)
			case "not-an-admin":
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"Forbidden"}`)
			case "other-app":
				fmt.Fprint(w, `{"status":"ok"}`)
			default:
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"message":"Invalid API key"}`)
			}
		},
	})
	ctx := context.Background()
	as := func(key string) *Conn { return newTestConn(server.URL, models.IntegrationCredentials{APIKey: key}) }

	require.NoError(t, impl.Test(ctx, as("key")))
	payload, err := impl.Fetch(ctx, as("key"))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"photos": int64(2), "videos": int64(1), "storage": "3.8 MB"}, payload.KPIs)

	for _, key := range []string{"wrong", "other-permission", "not-an-admin"} {
		assert.ErrorIs(t, impl.Test(ctx, as(key)), errRejected, key)
	}
	assert.EqualError(t, impl.Test(ctx, as("other-app")), "/api/server/statistics returned an unexpected response")
	assertUnreachable(t, impl, "/api/server/statistics")
}
