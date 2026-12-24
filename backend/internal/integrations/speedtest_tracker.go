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
	// Not /results/latest: that is the running test while there is one, and
	// a 404 when there are no results yet
	const path = "/api/v1/results"
	var results struct {
		Data []struct {
			Status string `json:"status"`
			// Bits per second; the download and upload fields are in bytes
			Download *float64 `json:"download_bits"`
			Upload   *float64 `json:"upload_bits"`
			Ping     *float64 `json:"ping"`
		} `json:"data"`
	}
	if err := getJSON(ctx, conn, path+"?sort=-created_at&page%5Bsize%5D=10", speedtestTrackerAuth(conn), &results); err != nil {
		return nil, err
	}
	if results.Data == nil {
		return nil, errors.New(path + " returned an unexpected response")
	}

	kpis := map[string]any{}
	set := func(key string, value *float64, divisor float64) {
		if value != nil {
			kpis[key] = math.Round(*value/divisor*10) / 10
		}
	}
	for _, result := range results.Data {
		// Tests that are running or were skipped measured nothing
		if result.Status != "completed" && result.Status != "failed" {
			continue
		}
		// A failed test has no values: the tile shows "-", not an older speed
		if result.Status == "completed" {
			set("download", result.Download, 1e6)
			set("upload", result.Upload, 1e6)
			set("ping", result.Ping, 1)
		}
		break
	}
	return &Payload{KPIs: kpis}, nil
}
