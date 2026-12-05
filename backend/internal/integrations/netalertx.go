package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

// netalertx shows the device counts of a NetAlertX network scanner
type netalertx struct{}

func init() { Register(netalertx{}) }

func (netalertx) Kind() string { return "netalertx" }

func (netalertx) Meta() Meta {
	return Meta{
		Name: "NetAlertX",
		Icon: "netalertx",
		// The API server, not the web interface (20211)
		DefaultPort: 20212,
		AuthTypes:   []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "connected", Label: "Connected"},
			{Key: "new", Label: "New"},
			{Key: "down", Label: "Down"},
			{Key: "total", Label: "Devices"},
		},
		Hint:     "The address of the API server (port 20212 by default), with the API_TOKEN from the settings.",
		ReadOnly: true,
	}
}

func netalertxAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+conn.Creds.Token) }
}

// totals reads /devices/totals: all, connected, favorites, new, down, archived
func (netalertx) totals(ctx context.Context, conn *Conn) ([]float64, error) {
	var totals []float64
	if err := getJSON(ctx, conn, "/devices/totals", netalertxAuth(conn), &totals); err != nil {
		return nil, err
	}
	if len(totals) < 5 {
		return nil, errors.New("/devices/totals returned an unexpected response")
	}
	return totals, nil
}

func (n netalertx) Test(ctx context.Context, conn *Conn) error {
	_, err := n.totals(ctx, conn)
	return err
}

func (n netalertx) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	totals, err := n.totals(ctx, conn)
	if err != nil {
		return nil, err
	}
	return &Payload{KPIs: map[string]any{
		"total":     int(totals[0]),
		"connected": int(totals[1]),
		"new":       int(totals[3]),
		"down":      int(totals[4]),
	}}, nil
}
