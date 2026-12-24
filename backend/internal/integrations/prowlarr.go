package integrations

import (
	"context"
	"errors"
	"net/http"
	"time"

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

func (k prowlarr) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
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
	// The last 24 hours: without a date Prowlarr reads its whole history
	var stats struct {
		Indexers []struct {
			Queries     int `json:"numberOfQueries"`
			RSSQueries  int `json:"numberOfRssQueries"`
			AuthQueries int `json:"numberOfAuthQueries"`
			Grabs       int `json:"numberOfGrabs"`
		} `json:"indexers"`
	}
	since := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	if err := getJSON(ctx, conn, "/api/v1/indexerstats?startDate="+since, prowlarrAuth(conn), &stats); err != nil {
		return nil, err
	}
	if stats.Indexers == nil {
		return nil, errors.New("/api/v1/indexerstats returned an unexpected response")
	}
	// All three together are the queries on Prowlarr's own Stats page
	var queries, grabs int
	for _, indexer := range stats.Indexers {
		queries += indexer.Queries + indexer.RSSQueries + indexer.AuthQueries
		grabs += indexer.Grabs
	}
	return &Payload{KPIs: map[string]any{
		"indexers": indexers,
		"failing":  failing,
		"queries":  queries,
		"grabs":    grabs,
	}}, nil
}
