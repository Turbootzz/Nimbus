package integrations

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/nimbus/backend/internal/models"
)

// SiteWatcher publishes the sites of a status page as JSON at
// <status page>/data. Nimbus reads a public page, so it sends no credentials.
type siteWatcher struct{}

func init() { Register(siteWatcher{}) }

func (siteWatcher) Kind() string { return "sitewatcher" }

func (siteWatcher) Meta() Meta {
	return Meta{
		Name:        "SiteWatcher",
		DefaultPort: 8080,
		AuthTypes:   []string{models.IntegrationAuthNone},
		KPIs: []KPI{
			{Key: "available", Label: "Available"},
			{Key: "unavailable", Label: "Unavailable"},
			{Key: "uptime", Label: "Uptime 24h", Unit: "%"},
		},
		URLHint: "https://sitewatcher.lan/homelab",
		Hint:    "Enter the address of a public status page.",
	}
}

func (k siteWatcher) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
}

func (siteWatcher) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	// The /data link may have been pasted, so an address that ends in /data
	// is read as that link first. A page whose slug is "data" answers that
	// with its HTML, and is then read as the page.
	base, pasted := strings.CutSuffix(conn.BaseURL, "/data")
	if !pasted {
		return siteWatcherPage(ctx, conn)
	}
	link := *conn
	link.BaseURL = base
	payload, err := siteWatcherPage(ctx, &link)
	if err != nil {
		if payload, pageErr := siteWatcherPage(ctx, conn); pageErr == nil {
			return payload, nil
		}
	}
	return payload, err
}

// siteWatcherPage reads the status page at conn.BaseURL
func siteWatcherPage(ctx context.Context, conn *Conn) (*Payload, error) {
	// A day of buckets per site (~30 KB each) comes along; only these are decoded
	var report struct {
		Domains []struct {
			CurrentState string `json:"current_state"`
		} `json:"domains"`
		Totals *struct {
			SampleCount int `json:"sample_count"`
			// null when there are only unknown samples
			SuccessPercent *float64 `json:"success_percent"`
		} `json:"totals"`
	}
	if err := getJSON(ctx, conn, "/data?days=1", nil, &report); err != nil {
		return nil, err
	}
	// JSON from another app is not SiteWatcher, even with a 200
	if report.Domains == nil || report.Totals == nil {
		return nil, errors.New("/data returned an unexpected response")
	}

	// Paused sites and sites without recent data are not counted
	var available, unavailable int
	for _, domain := range report.Domains {
		switch domain.CurrentState {
		case "available":
			available++
		case "unavailable":
			unavailable++
		}
	}
	kpis := map[string]any{"available": available, "unavailable": unavailable}
	// Without samples there is no uptime: the tile shows "-", not 0 %
	if totals := report.Totals; totals.SampleCount > 0 && totals.SuccessPercent != nil {
		// Two decimals, like Uptime Kuma: 99.95 and 100 are not the same
		kpis["uptime"] = math.Round(*totals.SuccessPercent*100) / 100
	}
	return &Payload{KPIs: kpis}, nil
}
