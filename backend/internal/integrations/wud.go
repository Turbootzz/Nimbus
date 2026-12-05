package integrations

import (
	"context"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

// wud counts the containers What's Up Docker watches and how many of them
// have a newer image
type wud struct{}

func init() { Register(wud{}) }

func (wud) Kind() string { return "wud" }

func (wud) Meta() Meta {
	return Meta{
		Name:        "What's Up Docker",
		Icon:        "whats-up-docker",
		DefaultPort: 3000,
		// A personal API token (sent as a bearer token), the user and
		// password of an instance with basic authentication, or nothing
		AuthTypes: []string{models.IntegrationAuthToken, models.IntegrationAuthBasic, models.IntegrationAuthNone},
		KPIs: []KPI{
			{Key: "containers", Label: "Containers"},
			{Key: "updates", Label: "Updates"},
		},
		ReadOnly: true,
	}
}

func wudAuth(conn *Conn) authFunc {
	return func(r *http.Request) {
		switch {
		case conn.Creds.Token != "":
			r.Header.Set("Authorization", "Bearer "+conn.Creds.Token)
		case conn.Creds.Username != "":
			r.SetBasicAuth(conn.Creds.Username, conn.Creds.Password)
		}
	}
}

func (w wud) Test(ctx context.Context, conn *Conn) error {
	_, err := w.Fetch(ctx, conn)
	return err
}

func (wud) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	var containers, updates int
	err := eachJSON(ctx, conn, "/api/containers", wudAuth(conn), func(c struct {
		UpdateAvailable bool `json:"updateAvailable"`
	}) {
		containers++
		if c.UpdateAvailable {
			updates++
		}
	})
	if err != nil {
		return nil, err
	}
	return &Payload{KPIs: map[string]any{
		"containers": containers,
		"updates":    updates,
	}}, nil
}
