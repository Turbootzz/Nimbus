package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// n8nExecutions builds a page of failed executions, started the given
// number of hours ago
func n8nExecutions(nextCursor string, hoursAgo ...float64) string {
	items := make([]string, len(hoursAgo))
	for i, hours := range hoursAgo {
		started := time.Now().Add(-time.Duration(hours * float64(time.Hour)))
		items[i] = fmt.Sprintf(`{"id":"%d","status":"error","startedAt":%q}`, i, started.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	cursor, _ := json.Marshal(nextCursor)
	if nextCursor == "" {
		cursor = []byte("null")
	}
	return fmt.Sprintf(`{"data":[%s],"nextCursor":%s}`, strings.Join(items, ","), cursor)
}

func n8nKeyed(t *testing.T, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-N8N-API-KEY") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		assert.NotContains(t, r.URL.RawQuery, "key")
		handler(w, r)
	}
}

func TestN8n(t *testing.T) {
	impl := registered(t, "n8n")
	executions := n8nExecutions("", 1, 23, 25, 300)
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/v1/workflows": n8nKeyed(t, func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			switch {
			case query.Get("limit") == "1": // the connection test
				fmt.Fprint(w, `{"data":[{"id":"a"}],"nextCursor":"more"}`)
			case query.Get("active") != "true" || query.Get("limit") != "250":
				t.Errorf("unexpected query %s", r.URL.RawQuery)
			case query.Get("cursor") == "":
				fmt.Fprint(w, `{"data":[{"id":"a"},{"id":"b"}],"nextCursor":"page 2"}`)
			case query.Get("cursor") == "page 2":
				fmt.Fprint(w, `{"data":[{"id":"c"}],"nextCursor":null}`)
			default:
				t.Errorf("unexpected cursor %q", query.Get("cursor"))
			}
		}),
		"GET /api/v1/executions": n8nKeyed(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "error", r.URL.Query().Get("status"))
			assert.Equal(t, "250", r.URL.Query().Get("limit"))
			fmt.Fprint(w, executions)
		}),
	})
	ctx := context.Background()
	conn := newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"})

	require.NoError(t, impl.Test(ctx, conn))
	payload, err := impl.Fetch(ctx, conn)
	require.NoError(t, err)
	// Workflows over two pages; only the failures of the last 24 hours
	assert.Equal(t, map[string]any{"workflows": 3, "failed": 2}, payload.KPIs)

	// No failures at all
	executions = `{"data":[],"nextCursor":null}`
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, 0, payload.KPIs["failed"])

	// A full page of recent failures with more to come
	recent := make([]float64, 250)
	executions = n8nExecutions("next", recent...)
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, "250+", payload.KPIs["failed"])

	// A full page that is also the last one is an exact count
	executions = n8nExecutions("", recent...)
	payload, err = impl.Fetch(ctx, conn)
	require.NoError(t, err)
	assert.Equal(t, 250, payload.KPIs["failed"])

	assert.ErrorIs(t, impl.Test(ctx, newTestConn(server.URL, models.IntegrationCredentials{APIKey: "wrong"})), errRejected)
	assertUnreachable(t, impl, "/api/v1/workflows")
}

// A workflow list that never ends is cut off after a few pages
func TestN8n_WorkflowPagesAreCapped(t *testing.T) {
	impl := registered(t, "n8n")
	pages := 0
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/v1/workflows": func(w http.ResponseWriter, r *http.Request) {
			pages++
			fmt.Fprint(w, `{"data":[{"id":"a"}],"nextCursor":"again"}`)
		},
		"GET /api/v1/executions": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"data":[],"nextCursor":null}`)
		},
	})
	payload, err := impl.Fetch(context.Background(), newTestConn(server.URL, models.IntegrationCredentials{APIKey: "key"}))
	require.NoError(t, err)
	assert.Equal(t, n8nMaxPages, pages)
	assert.Equal(t, n8nMaxPages, payload.KPIs["workflows"])
}
