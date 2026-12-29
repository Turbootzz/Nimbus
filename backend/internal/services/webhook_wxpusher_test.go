package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/utils"
)

const wxPusherTestToken = "SPT_example"

func TestWxPusherTarget(t *testing.T) {
	if !models.IsValidWebhookFormat(models.WebhookFormatWxPusher) {
		t.Fatal("WxPusher should be a valid notification target")
	}
	for _, token := range []string{"", "SPT_", "SPT_one,SPT_two", "wrong", "SPT_a b"} {
		hook := models.Webhook{Format: models.WebhookFormatWxPusher}
		if fields := PrepareWebhookTarget(&hook, &models.WebhookCredentials{Token: token}); fields["token"] == "" {
			t.Errorf("invalid token %q was accepted", token)
		}
	}
	hook := models.Webhook{Format: models.WebhookFormatWxPusher, URL: "http://example.invalid", Options: models.WebhookOptions{ChatID: "42", Priority: 5}}
	creds := models.WebhookCredentials{Token: wxPusherTestToken, UserKey: "unused"}
	if fields := PrepareWebhookTarget(&hook, &creds); len(fields) != 0 {
		t.Fatal(fields)
	}
	if hook.URL != models.WxPusherAPIURL || !hook.VerifyTLS || hook.Options != (models.WebhookOptions{}) || creds.UserKey != "" {
		t.Fatal("expected a fixed TLS endpoint with no extra options or user key")
	}
	if fields := PrepareWebhookTarget(&hook, nil); len(fields) != 0 {
		t.Fatal("editing without replacing the saved token should be allowed")
	}
}

type wxPusherTransport func(*http.Request) (*http.Response, error)

func (f wxPusherTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWxPusherDelivery(t *testing.T) {
	notifier := NewWebhookNotifier(nil, nil)
	cipher, err := utils.NewCipher(bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatal(err)
	}
	notifier.cipher = cipher
	hook := &models.Webhook{ID: "wx-test", Format: models.WebhookFormatWxPusher, URL: models.WxPusherAPIURL, VerifyTLS: true}
	hook.CredentialsEnc, err = notifier.encryptCredentials(models.WebhookCredentials{Token: wxPusherTestToken}, hook.ID)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(hook.ToResponse())
	if err != nil || bytes.Contains(public, []byte(wxPusherTestToken)) || !hook.ToResponse().HasCredentials {
		t.Fatal("stored credentials must stay private")
	}

	const accepted = `{"success":true,"code":1000,"data":[{"code":1000}]}`
	for _, tc := range []struct {
		name, status, serviceID, content string
		code                             int
		body                             string
		wantOK                           bool
	}{
		{"offline", models.StatusOffline, "svc", "Nimbus: A service is offline. Check your dashboard.", 200, accepted, true},
		{"online", models.StatusOnline, "svc", "Nimbus: A service is back online.", 200, accepted, true},
		{"test", models.StatusOffline, testWebhookServiceID, "Nimbus: This is a test notification.", 200, accepted, true},
		{"redirect", models.StatusOffline, "svc", "", 307, accepted, false},
		{"http error", models.StatusOffline, "svc", "", 400, `{"error":"SPT_example"}`, false},
		{"bad response", models.StatusOffline, "svc", "", 200, "not JSON", false},
		{"oversized", models.StatusOffline, "svc", "", 200, accepted + strings.Repeat(" ", 16<<10), false},
		{"rejected", models.StatusOffline, "svc", "", 200, `{"code":1001,"data":[{"code":1000}]}`, false},
		{"rejected request", models.StatusOffline, "svc", "", 200, `{"success":false,"code":1000,"data":[{"code":1000}]}`, false},
		{"multiple recipients", models.StatusOffline, "svc", "", 200, `{"code":1000,"data":[{"code":1000},{"code":1000}]}`, false},
		{"missing recipient", models.StatusOffline, "svc", "", 200, `{"code":1000,"data":[]}`, false},
		{"rejected recipient", models.StatusOffline, "svc", "", 200, `{"code":1000,"data":[{"code":1001,"msg":"SPT_example"}]}`, false},
		{"explicit failure", models.StatusOffline, "svc", "", 200, `{"code":1000,"data":[{"code":1000,"success":false}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			notifier.httpClient.Transport = wxPusherTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodPost || req.URL.String() != models.WxPusherAPIURL || req.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected endpoint or content type")
				}
				if tc.content != "" {
					var body map[string]any
					want := map[string]any{"spt": wxPusherTestToken, "contentType": float64(1), "content": tc.content}
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil || !reflect.DeepEqual(body, want) {
						t.Fatal("expected only the SPT and fixed plain-text status")
					}
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{"Location": []string{"/redirect"}}}, nil
			})
			detail := "private error"
			event := NotificationEvent{ServiceID: tc.serviceID, ServiceName: "private service", ServiceURL: "https://internal.invalid", NewStatus: tc.status, ErrorMsg: &detail}
			code, reason := notifier.deliver(context.Background(), hook, event)
			if calls != 1 || code != tc.code || (reason == "") != tc.wantOK || strings.Contains(reason, wxPusherTestToken) {
				t.Errorf("unexpected delivery result (status %d, calls %d)", code, calls)
			}
		})
	}
}
