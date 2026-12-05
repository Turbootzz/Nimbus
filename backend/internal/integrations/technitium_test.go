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

func TestTechnitium(t *testing.T) {
	impl := registered(t, "technitium")
	server := fakeApp(t, map[string]http.HandlerFunc{
		"POST /api/dashboard/stats/get": func(w http.ResponseWriter, r *http.Request) {
			// The token travels in the form body, never in the URL
			assert.Empty(t, r.URL.RawQuery)
			assert.Equal(t, "LastHour", r.PostFormValue("type"))
			switch r.PostFormValue("token") {
			case "good":
				fmt.Fprint(w, `{"response":{"stats":{"totalQueries":2000,"totalBlocked":500,"totalCached":1210,"totalClients":14,"zones":3}},"status":"ok"}`)
			case "limited":
				fmt.Fprint(w, `{"status":"error","errorMessage":"Access was denied."}`)
			case "quiet":
				fmt.Fprint(w, `{"response":{"stats":{"totalQueries":0,"totalBlocked":0,"totalCached":0,"totalClients":0}},"status":"ok"}`)
			default:
				fmt.Fprint(w, `{"status":"invalid-token","errorMessage":"Invalid token or session expired."}`)
			}
		},
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{Token: "good"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"queries": int64(2000), "blocked": 25, "cached": 61, "clients": int64(14)}, payload.KPIs)

	// No queries in the last hour: no division by zero
	payload, err = impl.Fetch(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "quiet"}))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"queries": int64(0), "blocked": 0, "cached": 0, "clients": int64(0)}, payload.KPIs)

	// A wrong token is answered with status 200 and "invalid-token"
	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "wrong"})), errRejected)

	// Any other refusal gives the server's reason
	err = impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{Token: "limited"}))
	require.Error(t, err)
	assert.Equal(t, "/api/dashboard/stats/get answered: Access was denied.", err.Error())

	assertUnreachable(t, impl, "/api/dashboard/stats/get")
}
