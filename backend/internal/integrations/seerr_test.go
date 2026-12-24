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

func TestSeerr(t *testing.T) {
	impl := registered(t, "seerr")
	// Answers of Seerr 3.5.2 (Overseerr and Jellyseerr leave out
	// "completed"), with one request done
	requests := `{"total":3,"movie":3,"tv":0,"pending":0,"approved":2,"declined":0,"processing":2,"available":0,"completed":1}`
	answer := func(body *string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Api-Key") != "key" {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"status":403,"error":"You do not have permission to access this endpoint"}`)
				return
			}
			fmt.Fprint(w, *body)
		}
	}
	issues := `{"total":4,"video":4,"audio":0,"subtitles":0,"others":0,"open":1,"closed":3}`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/v1/request/count": answer(&requests),
		"GET /api/v1/issue/count":   answer(&issues),
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"pending": 0, "processing": 2, "requests": 3, "issues": 1}, payload.KPIs)

	wrong := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "wrong"})
	assert.ErrorIs(t, impl.Test(ctx, wrong), errRejected)
	_, err = impl.Fetch(ctx, wrong)
	assert.ErrorIs(t, err, errRejected)
	assertUnreachable(t, impl, "/api/v1/request/count")

	// JSON from another app is an error, not zeros
	issues = `{"version":"1.0"}`
	_, err = impl.Fetch(ctx, conn)
	assert.EqualError(t, err, "/api/v1/issue/count returned an unexpected response")
	requests = `{"total":3}`
	assert.EqualError(t, impl.Test(ctx, conn), "/api/v1/request/count returned an unexpected response")
	requests = `{"version":"1.0"}`
	assert.EqualError(t, impl.Test(ctx, conn), "/api/v1/request/count returned an unexpected response")
	_, err = impl.Fetch(ctx, conn)
	assert.EqualError(t, err, "/api/v1/request/count returned an unexpected response")
}
