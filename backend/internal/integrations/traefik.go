package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

type traefik struct{}

func init() { Register(traefik{}) }

func (traefik) Kind() string { return "traefik" }

func (traefik) Meta() Meta {
	return Meta{
		Name:        "Traefik",
		Icon:        "traefik",
		DefaultPort: 8080,
		// Basic when the API is behind a basicAuth middleware, none for
		// api.insecure. Basic comes first: an import takes the first one and
		// then asks for the login, which it never copies.
		AuthTypes: []string{models.IntegrationAuthBasic, models.IntegrationAuthNone},
		KPIs: []KPI{
			{Key: "routers", Label: "Routers"},
			{Key: "services", Label: "Services"},
			{Key: "middlewares", Label: "Middlewares"},
			{Key: "errors", Label: "Errors"},
		},
		Hint: "Enter the address of the dashboard without /dashboard.",
	}
}

func traefikAuth(conn *Conn) authFunc {
	return func(r *http.Request) {
		if conn.Creds.Username != "" {
			r.SetBasicAuth(conn.Creds.Username, conn.Creds.Password)
		}
	}
}

func (k traefik) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
}

func (traefik) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	type section struct{ Total, Errors int }
	type protocol struct{ Routers, Services, Middlewares *section }
	var overview struct{ HTTP, TCP, UDP protocol }
	if err := getJSON(ctx, conn, "/api/overview", traefikAuth(conn), &overview); err != nil {
		return nil, err
	}
	// JSON from another app is not Traefik, even with a 200
	if overview.HTTP.Routers == nil {
		return nil, errors.New("/api/overview returned an unexpected response")
	}

	var failing int
	// UDP has no middlewares, so a section can be missing
	sum := func(sections ...*section) (total int) {
		for _, s := range sections {
			if s != nil {
				total += s.Total
				failing += s.Errors
			}
		}
		return total
	}
	kpis := map[string]any{
		"routers":     sum(overview.HTTP.Routers, overview.TCP.Routers, overview.UDP.Routers),
		"services":    sum(overview.HTTP.Services, overview.TCP.Services, overview.UDP.Services),
		"middlewares": sum(overview.HTTP.Middlewares, overview.TCP.Middlewares),
	}
	kpis["errors"] = failing
	return &Payload{KPIs: kpis}, nil
}
