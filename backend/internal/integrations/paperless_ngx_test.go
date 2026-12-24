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

// Answers of Paperless-ngx 3.6.3
func TestPaperlessNgx(t *testing.T) {
	impl := registered(t, "paperless_ngx")
	const statistics = `{"documents_total":%s,"documents_inbox":%s,"inbox_tag":null,"inbox_tags":null,"document_file_type_counts":[],"character_count":0,"tag_count":0,"correspondent_count":0,"document_type_count":0,"storage_path_count":0,"current_asn":0}`
	server := fakeApp(t, map[string]http.HandlerFunc{
		"GET /api/statistics/": func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("Authorization") {
			case "Token user":
				fmt.Fprintf(w, statistics, "3", "2")
			case "Token inbox-done":
				fmt.Fprintf(w, statistics, "3", "0")
			case "Token no-inbox-tag":
				fmt.Fprintf(w, statistics, "3", "null")
			case "Token new-install", "Token no-rights":
				fmt.Fprintf(w, statistics, "0", "null")
			case "Token other-app":
				fmt.Fprint(w, `{"status":"ok"}`)
			default:
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"detail":"Invalid token."}`)
			}
		},
		"GET /api/documents/": func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Token new-install" {
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"detail":"You do not have permission to perform this action."}`)
				return
			}
			fmt.Fprint(w, `{"count":0,"next":null,"previous":null,"results":[]}`)
		},
	})
	ctx := context.Background()
	as := func(token string) *Conn { return newTestConn(server.URL, models.IntegrationCredentials{Token: token}) }

	for token, want := range map[string]map[string]any{
		"user":       {"documents": int64(3), "inbox": int64(2)},
		"inbox-done": {"documents": int64(3), "inbox": int64(0)},
		// No inbox value: the tile shows "-", not 0
		"no-inbox-tag": {"documents": int64(3)},
		"new-install":  {"documents": int64(0)},
	} {
		require.NoError(t, impl.Test(ctx, as(token)), token)
		payload, err := impl.Fetch(ctx, as(token))
		require.NoError(t, err, token)
		assert.Equal(t, want, payload.KPIs, token)
	}

	assert.ErrorIs(t, impl.Test(ctx, as("wrong")), errRejected)
	// Paperless answers this user's statistics with zeros instead of a 403
	assert.ErrorIs(t, impl.Test(ctx, as("no-rights")), errRejected)
	_, err := impl.Fetch(ctx, as("no-rights"))
	assert.ErrorIs(t, err, errRejected)
	assert.EqualError(t, impl.Test(ctx, as("other-app")), "/api/statistics/ returned an unexpected response")
	assertUnreachable(t, impl, "/api/statistics/")
}
