package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/nimbus/backend/internal/models"
)

// railway shows the services of one Railway project and whether their
// latest deployments failed, over the public GraphQL API. It never calls
// the services themselves, so a sleeping service stays asleep.
type railway struct{}

func init() { Register(railway{}) }

func (railway) Kind() string { return "railway" }

func (railway) Meta() Meta {
	return Meta{
		Name:        "Railway",
		Icon:        "railway",
		DefaultPort: 443,
		// An account or workspace token
		AuthTypes: []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "services", Label: "Services"},
			{Key: "failed", Label: "Failed"},
			{Key: "deployed", Label: "Last deploy"},
		},
		Options: []Option{{
			Key:         "project",
			Label:       "Project ID",
			Help:        "Project settings, General. A project token does not work here: use an account token.",
			Placeholder: "00000000-0000-0000-0000-000000000000",
			Required:    true,
			MaxLength:   36,
			Pattern:     `[0-9a-fA-F\-]{36}`,
		}},
		URLHint: "https://backboard.railway.com",
	}
}

const railwayPath = "/graphql/v2"

const railwayQuery = `query($id: String!) {
  project(id: $id) { services { edges { node { id } } } }
  deployments(first: 100, input: {projectId: $id}) { edges { node { serviceId status createdAt } } }
}`

type railwayReply struct {
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Data struct {
		Project *struct {
			Services struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"services"`
		} `json:"project"`
		Deployments struct {
			Edges []struct {
				Node struct {
					ServiceID string    `json:"serviceId"`
					Status    string    `json:"status"`
					CreatedAt time.Time `json:"createdAt"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"deployments"`
	} `json:"data"`
}

func (railway) query(ctx context.Context, conn *Conn) (*railwayReply, error) {
	body, err := json.Marshal(map[string]any{
		"query":     railwayQuery,
		"variables": map[string]string{"id": conn.Option("project")},
	})
	if err != nil {
		return nil, err
	}
	var reply railwayReply
	err = doRequest(ctx, conn, http.MethodPost, railwayPath, bytes.NewReader(body),
		func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+conn.Creds.Token)
		},
		func(resp *http.Response) error { return json.NewDecoder(resp.Body).Decode(&reply) })
	if err != nil {
		return nil, err
	}
	// GraphQL reports errors with status 200
	if len(reply.Errors) > 0 {
		message := reply.Errors[0].Message
		if lower := strings.ToLower(message); strings.Contains(lower, "not authorized") || strings.Contains(lower, "unauthorized") {
			return nil, errRejected
		}
		return nil, fmt.Errorf("%s answered: %s", railwayPath, clip(message, 200))
	}
	if reply.Data.Project == nil {
		return nil, errors.New("the project was not found")
	}
	return &reply, nil
}

func (r railway) Test(ctx context.Context, conn *Conn) error {
	_, err := r.query(ctx, conn)
	return err
}

func (r railway) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	reply, err := r.query(ctx, conn)
	if err != nil {
		return nil, err
	}

	// The newest deployment of each service decides whether it failed
	type latest struct {
		at     time.Time
		failed bool
	}
	perService := map[string]latest{}
	var newest time.Time
	for _, edge := range reply.Data.Deployments.Edges {
		d := edge.Node
		if d.CreatedAt.After(newest) {
			newest = d.CreatedAt
		}
		if current, seen := perService[d.ServiceID]; !seen || d.CreatedAt.After(current.at) {
			perService[d.ServiceID] = latest{at: d.CreatedAt, failed: d.Status == "FAILED" || d.Status == "CRASHED"}
		}
	}
	failed := 0
	for _, service := range perService {
		if service.failed {
			failed++
		}
	}
	deployed := "-"
	if !newest.IsZero() {
		deployed = newest.UTC().Format("2 Jan 15:04") + " UTC"
	}
	return &Payload{KPIs: map[string]any{
		"services": len(reply.Data.Project.Services.Edges),
		"failed":   failed,
		"deployed": deployed,
	}}, nil
}
