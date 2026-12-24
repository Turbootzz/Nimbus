package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

// Seerr is the successor of Overseerr and Jellyseerr, which have the same
// endpoints
type seerr struct{}

func init() { Register(seerr{}) }

func (seerr) Kind() string { return "seerr" }

func (seerr) Meta() Meta {
	return Meta{
		Name:        "Seerr",
		Icon:        "seerr",
		DefaultPort: 5055,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "pending", Label: "Pending"},
			{Key: "processing", Label: "Processing"},
			{Key: "requests", Label: "Requests"},
			{Key: "issues", Label: "Issues"},
		},
		Hint: "Also for Overseerr and Jellyseerr.",
	}
}

func seerrAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("X-Api-Key", conn.Creds.APIKey) }
}

// The answer also has an "available" count, but that leaves out the requests
// that are done: on all three it drops to 0 once they are complete.
type seerrRequests struct {
	Total      *int `json:"total"`
	Pending    *int `json:"pending"`
	Processing *int `json:"processing"`
}

func readSeerrRequests(ctx context.Context, conn *Conn) (*seerrRequests, error) {
	var requests seerrRequests
	if err := getJSON(ctx, conn, "/api/v1/request/count", seerrAuth(conn), &requests); err != nil {
		return nil, err
	}
	if requests.Total == nil || requests.Pending == nil || requests.Processing == nil {
		return nil, errors.New("/api/v1/request/count returned an unexpected response")
	}
	return &requests, nil
}

// Test needs the key: /api/v1/status is public
func (seerr) Test(ctx context.Context, conn *Conn) error {
	_, err := readSeerrRequests(ctx, conn)
	return err
}

func (seerr) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	requests, err := readSeerrRequests(ctx, conn)
	if err != nil {
		return nil, err
	}
	var issues struct {
		Open *int `json:"open"`
	}
	if err := getJSON(ctx, conn, "/api/v1/issue/count", seerrAuth(conn), &issues); err != nil {
		return nil, err
	}
	if issues.Open == nil {
		return nil, errors.New("/api/v1/issue/count returned an unexpected response")
	}
	return &Payload{KPIs: map[string]any{
		"pending":    *requests.Pending,
		"processing": *requests.Processing,
		"requests":   *requests.Total,
		"issues":     *issues.Open,
	}}, nil
}
