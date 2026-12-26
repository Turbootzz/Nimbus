package integrations

import (
	"context"
	"errors"
	"net/http"

	"github.com/nimbus/backend/internal/models"
)

type paperlessNgx struct{}

func init() { Register(paperlessNgx{}) }

func (paperlessNgx) Kind() string { return "paperless_ngx" }

func (paperlessNgx) Meta() Meta {
	return Meta{
		Name:        "Paperless-ngx",
		Icon:        "paperless-ngx",
		DefaultPort: 8000,
		// The API auth token from the user's profile
		AuthTypes: []string{models.IntegrationAuthToken},
		KPIs: []KPI{
			{Key: "documents", Label: "Documents"},
			{Key: "inbox", Label: "Inbox"},
		},
		Hint: "The token's user needs permission to view documents or global statistics.",
	}
}

func paperlessNgxAuth(conn *Conn) authFunc {
	return func(r *http.Request) { r.Header.Set("Authorization", "Token "+conn.Creds.Token) }
}

func (k paperlessNgx) Test(ctx context.Context, conn *Conn) error {
	_, err := k.Fetch(ctx, conn)
	return err
}

func (paperlessNgx) Fetch(ctx context.Context, conn *Conn) (*Payload, error) {
	var stats struct {
		Total *int64 `json:"documents_total"`
		// null when there is no inbox tag, or none this user may see
		Inbox *int64 `json:"documents_inbox"`
	}
	if err := getJSON(ctx, conn, "/api/statistics/", paperlessNgxAuth(conn), &stats); err != nil {
		return nil, err
	}
	if stats.Total == nil {
		return nil, errors.New("/api/statistics/ returned an unexpected response")
	}
	// The statistics answer 0 to a user without rights on documents, the
	// document list refuses that user
	if *stats.Total == 0 {
		err := getJSON(ctx, conn, "/api/documents/?page_size=1", paperlessNgxAuth(conn), &struct{}{})
		if errors.Is(err, errRejected) {
			// The token itself is fine: the statistics accepted it
			return nil, errors.New("there are no documents, or the token's user may not view them")
		}
		if err != nil {
			return nil, err
		}
	}
	kpis := map[string]any{"documents": *stats.Total}
	// Without an inbox tag the tile shows "-", not 0
	if stats.Inbox != nil {
		kpis["inbox"] = *stats.Inbox
	}
	return &Payload{KPIs: kpis}, nil
}
