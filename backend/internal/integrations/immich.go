package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

type immich struct{}

func init() { Register(immich{}) }

func (immich) Kind() string { return "immich" }

func (immich) Meta() Meta {
	return Meta{
		Name:        "Immich",
		Icon:        "immich",
		DefaultPort: 2283,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "photos", Label: "Photos"},
			{Key: "videos", Label: "Videos"},
			{Key: "storage", Label: "Storage"},
		},
		Hint: "The API key must be an admin's and have the server.statistics permission.",
	}
}

func immichAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("X-Api-Key", conn.Creds.APIKey) }
}

// Test reads the statistics too: other endpoints accept a key that may not
func (k immich) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
}

func (immich) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	// Totals of all users
	var stats struct {
		Photos *int64 `json:"photos"`
		Videos int64  `json:"videos"`
		Usage  int64  `json:"usage"`
	}
	if err := getJSON(ctx, conn, "/api/server/statistics", immichAuth(conn), &stats); err != nil {
		return nil, err
	}
	// JSON from another app is not Immich, even with a 200
	if stats.Photos == nil {
		return nil, errors.New("/api/server/statistics returned an unexpected response")
	}
	return &Payload{KPIs: map[string]any{
		"photos":  *stats.Photos,
		"videos":  stats.Videos,
		"storage": formatBytes(stats.Usage),
	}}, nil
}
