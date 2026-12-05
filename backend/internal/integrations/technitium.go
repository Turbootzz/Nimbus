package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/nimbus/backend/internal/models"
)

// technitium reads the dashboard numbers of a Technitium DNS Server
type technitium struct{}

func init() { Register(technitium{}) }

func (technitium) Kind() string { return "technitium" }

func (technitium) Meta() Meta {
	return Meta{
		Name:        "Technitium DNS",
		Icon:        "technitium",
		DefaultPort: 5380,
		// An API token made under Administration, Sessions
		AuthTypes: []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "queries", Label: "Queries"},
			{Key: "blocked", Label: "Blocked", Unit: "%"},
			{Key: "cached", Label: "Cached", Unit: "%"},
			{Key: "clients", Label: "Clients"},
		},
		Hint: "Use an API token of a user that may only view the dashboard. The numbers cover the last hour.",
	}
}

const technitiumStatsPath = "/api/dashboard/stats/get"

type technitiumStats struct {
	Queries int64 `json:"totalQueries"`
	Blocked int64 `json:"totalBlocked"`
	Cached  int64 `json:"totalCached"`
	Clients int64 `json:"totalClients"`
}

// stats asks for the last hour. The API takes its token as a parameter
// only, so it goes in a form body: never in the URL, where proxies log it.
func (technitium) stats(ctx context.Context, conn *Conn) (*technitiumStats, error) {
	form := url.Values{"token": {conn.Creds.Token}, "type": {"LastHour"}}
	var reply struct {
		Status       string `json:"status"`
		ErrorMessage string `json:"errorMessage"`
		Response     struct {
			Stats technitiumStats `json:"stats"`
		} `json:"response"`
	}
	err := doRequest(ctx, conn, http.MethodPost, technitiumStatsPath, strings.NewReader(form.Encode()),
		func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		func(resp *http.Response) error { return json.NewDecoder(resp.Body).Decode(&reply) })
	if err != nil {
		return nil, err
	}
	// Errors come with status 200 and their own status field
	switch reply.Status {
	case "ok":
		return &reply.Response.Stats, nil
	case "invalid-token":
		return nil, errRejected
	}
	reason := reply.ErrorMessage
	if reason == "" {
		reason = reply.Status
	}
	return nil, fmt.Errorf("%s answered: %s", technitiumStatsPath, clip(reason, 200))
}

func (t technitium) Test(ctx context.Context, conn *Conn) error {
	_, err := t.stats(ctx, conn)
	return err
}

func (t technitium) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	stats, err := t.stats(ctx, conn)
	if err != nil {
		return nil, err
	}
	return &Payload{KPIs: map[string]any{
		"queries": stats.Queries,
		"blocked": percent(float64(stats.Blocked), float64(stats.Queries)),
		"cached":  percent(float64(stats.Cached), float64(stats.Queries)),
		"clients": stats.Clients,
	}}, nil
}
