package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nimbus/backend/internal/models"
)

// webhookAction is a button for a webhook: its one action POSTs a JSON body
// to the URL, for example to start an n8n workflow. It shows no numbers.
type webhookAction struct{}

func init() { Register(webhookAction{}) }

func (webhookAction) Kind() string { return "webhook" }

// webhookReplyChars is how much of the answer the user gets to see
const webhookReplyChars = 200

func (webhookAction) Meta() Meta {
	return Meta{
		Name:        "Webhook action",
		Icon:        "webhooks",
		DefaultPort: 443,
		AuthTypes:   []string{models.IntegrationAuthNone, models.IntegrationAuthToken, models.IntegrationAuthBasic},
		Options: []Option{{
			Key:         "body",
			Label:       "Body (JSON)",
			Help:        "Sent with every run. Leave empty for {}.",
			Placeholder: `{"source":"nimbus"}`,
			MaxLength:   1000,
		}},
		URLHint: "https://n8n.example.com/webhook/your-path",
		Hint:    "The whole webhook URL. Testing only checks the settings: a request would run the webhook.",
		// The server sends a request wherever the URL points
		AdminOnly: true,
	}
}

func (webhookAction) Actions() []Action {
	return []Action{{Key: "run", Label: "Run", Confirm: "Send the request now?"}}
}

func webhookBody(conn *Conn) (string, error) {
	body := strings.TrimSpace(conn.Option("body"))
	if body == "" {
		return "{}", nil
	}
	if !json.Valid([]byte(body)) {
		return "", errors.New("the body is not valid JSON")
	}
	return body, nil
}

// Test can't call the webhook without running it, so it checks the body only
func (webhookAction) Test(_ context.Context, conn *Conn) error {
	_, err := webhookBody(conn)
	return err
}

func (webhookAction) Fetch(context.Context, *Conn) (*Payload, error) {
	return &Payload{}, nil
}

func (webhookAction) Run(ctx context.Context, conn *Conn, action string) (string, error) {
	if action != "run" {
		return "", errors.New("unknown action")
	}
	body, err := webhookBody(conn)
	if err != nil {
		return "", err
	}
	var reply string
	err = doRequest(ctx, conn, http.MethodPost, "", strings.NewReader(body),
		func(r *http.Request) {
			r.Header.Set("Content-Type", "application/json")
			switch {
			case conn.Creds.Token != "":
				r.Header.Set("Authorization", "Bearer "+conn.Creds.Token)
			case conn.Creds.Username != "":
				r.SetBasicAuth(conn.Creds.Username, conn.Creds.Password)
			}
		},
		func(resp *http.Response) error {
			// Only the start of the answer is shown
			excerpt, err := io.ReadAll(io.LimitReader(resp.Body, 4*webhookReplyChars))
			reply = clip(strings.TrimSpace(string(excerpt)), webhookReplyChars)
			return err
		})
	if errors.Is(err, errRejected) {
		return "", err
	}
	if err != nil {
		// The path is empty here, so the error starts at its verb
		return "", errors.New("the webhook" + err.Error())
	}
	if reply == "" {
		return "Sent.", nil
	}
	return "Sent. Answer: " + reply, nil
}
