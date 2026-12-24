package integrations

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

type speedtestTracker struct{}

func init() { Register(speedtestTracker{}) }

func (speedtestTracker) Kind() string { return "speedtest_tracker" }

func (speedtestTracker) Meta() Meta {
	return Meta{
		Name:        "Speedtest Tracker",
		Icon:        "speedtest-tracker",
		DefaultPort: 8080,
		AuthTypes:   []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "download", Label: "Down", Unit: "Mbps"},
			{Key: "upload", Label: "Up", Unit: "Mbps"},
			{Key: "ping", Label: "Ping", Unit: "ms"},
		},
	}
}

func speedtestTrackerAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+conn.Creds.Token) }
}

func (k speedtestTracker) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
}

func (speedtestTracker) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	// The last finished test. Not /results/latest: that is also a running or
	// skipped test, and a 404 when there are no results yet.
	const path = "/api/v1/results"
	var results struct {
		Data []struct {
			// Bytes per second. The app leaves out download_bits and
			// upload_bits when they are 0.
			Download *float64 `json:"download"`
			Upload   *float64 `json:"upload"`
			Ping     *float64 `json:"ping"`
		} `json:"data"`
	}
	if err := getJSON(ctx, conn, path+"?filter%5Bstatus%5D=completed,failed&sort=-created_at&page%5Bsize%5D=1", speedtestTrackerAuth(conn), &results); err != nil {
		return nil, err
	}
	if results.Data == nil {
		return nil, errors.New(path + " returned an unexpected response")
	}

	kpis := map[string]any{}
	set := func(key string, value *float64, factor float64) {
		if value != nil {
			kpis[key] = math.Round(*value*factor*10) / 10
		}
	}
	// A failed test has no values: the tile shows "-", not an older speed
	if len(results.Data) > 0 {
		set("download", results.Data[0].Download, 8/1e6)
		set("upload", results.Data[0].Upload, 8/1e6)
		set("ping", results.Data[0].Ping, 1)
	}
	return &Payload{KPIs: kpis}, nil
}
