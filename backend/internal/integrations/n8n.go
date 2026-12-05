package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/nimbus/backend/internal/models"
)

// n8n counts the active workflows and the executions that failed in the
// last 24 hours, over the public API (/api/v1)
type n8n struct{}

func init() { Register(n8n{}) }

func (n8n) Kind() string { return "n8n" }

const (
	// The API returns 250 items a page at most
	n8nPageSize = 250
	// Workflows are counted over at most this many pages
	n8nMaxPages = 4
	// Failed executions are counted over this window
	n8nFailedWindow = 24 * time.Hour
)

func (n8n) Meta() Meta {
	return Meta{
		Name:        "n8n",
		Icon:        "n8n",
		DefaultPort: 5678,
		// Settings, n8n API
		AuthTypes: []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "workflows", Label: "Active"},
			{Key: "failed", Label: "Failed 24h"},
		},
		ReadOnly: true,
	}
}

// n8nAuth puts the key in a header, never in the URL
func n8nAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("X-N8N-API-KEY", conn.Creds.APIKey) }
}

// n8nPage is one page of a list. NextCursor is empty on the last one.
type n8nPage[T any] struct {
	Data       []T    `json:"data"`
	NextCursor string `json:"nextCursor"`
}

func (n8n) Test(ctx context.Context, conn *Conn) error {
	var page n8nPage[json.RawMessage]
	return getJSON(ctx, conn, "/api/v1/workflows?limit=1", n8nAuth(conn), &page)
}

func (n8n) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	limit := strconv.Itoa(n8nPageSize)

	workflows, cursor := 0, ""
	for range n8nMaxPages {
		path := "/api/v1/workflows?active=true&limit=" + limit
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var page n8nPage[json.RawMessage]
		if err := getJSON(ctx, conn, path, n8nAuth(conn), &page); err != nil {
			return nil, err
		}
		workflows += len(page.Data)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}

	// Newest first, so one page is enough unless all of it is recent
	var executions n8nPage[struct {
		StartedAt time.Time `json:"startedAt"`
	}]
	if err := getJSON(ctx, conn, "/api/v1/executions?status=error&limit="+limit, n8nAuth(conn), &executions); err != nil {
		return nil, err
	}
	since := time.Now().Add(-n8nFailedWindow)
	failed := 0
	for _, execution := range executions.Data {
		if execution.StartedAt.After(since) {
			failed++
		}
	}
	var failedKPI any = failed
	if failed == n8nPageSize && executions.NextCursor != "" {
		// There may be more on the next page
		failedKPI = fmt.Sprintf("%d+", failed)
	}

	return &Payload{KPIs: map[string]any{
		"workflows": workflows,
		"failed":    failedKPI,
	}}, nil
}
