package integrations

import (
	"context"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

// Prowlarr is on API v1 and has no library or queue, so it is no arrKind
type prowlarr struct{}

func init() { Register(prowlarr{}) }

func (prowlarr) Kind() string { return "prowlarr" }

func (prowlarr) Meta() Meta {
	return Meta{
		Name:        "Prowlarr",
		Icon:        "prowlarr",
		DefaultPort: 9696,
		AuthTypes:   []string{models.IntegrationAuthAPIKey},
		KPIs: []KPI{
			{Key: "indexers", Label: "Indexers"},
			{Key: "failing", Label: "Failing"},
			{Key: "queries", Label: "Queries"},
			{Key: "grabs", Label: "Grabs"},
		},
	}
}

func prowlarrAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("X-Api-Key", conn.Creds.APIKey) }
}

func (prowlarr) Test(ctx context.Context, conn *Conn) error {
	var status map[string]any
	return getJSON(ctx, conn, "/api/v1/system/status", prowlarrAuth(conn), &status)
}

func (prowlarr) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	// The indexers Prowlarr skips for now because they failed
	blocked := map[int]bool{}
	err := eachJSON(ctx, conn, "/api/v1/indexerstatus", prowlarrAuth(conn), func(s struct {
		IndexerID int `json:"indexerId"`
	}) {
		blocked[s.IndexerID] = true
	})
	if err != nil {
		return nil, err
	}
	var indexers, failing int
	err = eachJSON(ctx, conn, "/api/v1/indexer", prowlarrAuth(conn), func(i struct {
		ID     int  `json:"id"`
		Enable bool `json:"enable"`
	}) {
		if !i.Enable {
			return
		}
		indexers++
		if blocked[i.ID] {
			failing++
		}
	})
	if err != nil {
		return nil, err
	}
	// Totals over the history Prowlarr keeps (30 days by default), like its
	// own Stats page
	var stats struct {
		Indexers []struct {
			Queries int `json:"numberOfQueries"`
			Grabs   int `json:"numberOfGrabs"`
		} `json:"indexers"`
	}
	if err := getJSON(ctx, conn, "/api/v1/indexerstats", prowlarrAuth(conn), &stats); err != nil {
		return nil, err
	}
	var queries, grabs int
	for _, indexer := range stats.Indexers {
		queries += indexer.Queries
		grabs += indexer.Grabs
	}
	return &Payload{KPIs: map[string]any{
		"indexers": indexers,
		"failing":  failing,
		"queries":  queries,
		"grabs":    grabs,
	}}, nil
}
