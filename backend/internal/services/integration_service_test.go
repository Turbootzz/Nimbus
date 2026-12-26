package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nimbus/backend/internal/integrations"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSecret = "sup3r-s3cret/key+value"

// fakeKind pings BaseURL/ping and puts the API key in the query string, like
// some real apps do, so redaction of net/http errors is exercised.
type fakeKind struct{}

func (fakeKind) Kind() string { return "svc-fake" }
func (fakeKind) Meta() integrations.Meta {
	return integrations.Meta{Name: "Fake", AuthTypes: []string{
		models.IntegrationAuthAPIKey, models.IntegrationAuthBasic, models.IntegrationAuthNone,
	}, Options: []integrations.Option{{Key: "node", Label: "Node"}}}
}
func (fakeKind) Test(ctx context.Context, conn *integrations.Conn) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, conn.BaseURL+"/ping?apikey="+url.QueryEscape(conn.Creds.APIKey), nil)
	if err != nil {
		return err
	}
	resp, err := conn.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}
func (fakeKind) Fetch(context.Context, *integrations.Conn) (*integrations.Payload, error) {
	return &integrations.Payload{}, nil
}

type panicKind struct{ fakeKind }

func (panicKind) Kind() string                                   { return "svc-panic" }
func (panicKind) Test(context.Context, *integrations.Conn) error { panic("boom") }
func (panicKind) Fetch(context.Context, *integrations.Conn) (*integrations.Payload, error) {
	panic("boom")
}

// optionsKind declares options, to exercise their validation
type optionsKind struct{ fakeKind }

func (optionsKind) Kind() string { return "svc-options" }
func (optionsKind) Meta() integrations.Meta {
	return integrations.Meta{Name: "Options", AuthTypes: []string{models.IntegrationAuthNone}, Options: []integrations.Option{
		{Key: "site", Label: "Site", Required: true, MaxLength: 5},
		{Key: "entity", Label: "Entity", Placeholder: "sensor.temp", Pattern: `[a-z]+\.[a-z]+`},
		{Key: "limit", Label: "Limit", Type: integrations.OptionNumber},
	}}
}

func init() {
	integrations.Register(optionsKind{})
	integrations.Register(fakeKind{})
	integrations.Register(panicKind{})
}

// fakeIntegrationRepo is an in-memory IntegrationRepositoryInterface
type fakeIntegrationRepo struct {
	// unused integrations are left out of ListInUse
	unused map[string]bool
	items  map[string]models.Integration
	blobs  map[string][]byte
}

func newFakeIntegrationRepo() *fakeIntegrationRepo {
	return &fakeIntegrationRepo{items: map[string]models.Integration{}, blobs: map[string][]byte{}}
}

func (r *fakeIntegrationRepo) get(id, userID string) (models.Integration, error) {
	i, ok := r.items[id]
	if !ok || i.UserID != userID {
		return i, repository.ErrIntegrationNotFound
	}
	return i, nil
}

func (r *fakeIntegrationRepo) Create(_ context.Context, i *models.Integration, blob []byte, _ int) error {
	if i.ID == "" {
		i.ID = uuid.New().String()
	}
	i.HasCredentials = blob != nil
	r.items[i.ID], r.blobs[i.ID] = *i, blob
	return nil
}

func (r *fakeIntegrationRepo) GetByID(_ context.Context, id, userID string) (*models.Integration, error) {
	i, err := r.get(id, userID)
	if err != nil {
		return nil, err
	}
	return &i, nil
}

func (r *fakeIntegrationRepo) GetCredentials(_ context.Context, i *models.Integration) ([]byte, error) {
	stored, err := r.get(i.ID, i.UserID)
	if err != nil {
		return nil, err
	}
	if stored.BaseURL != i.BaseURL || stored.AuthType != i.AuthType {
		return nil, repository.ErrIntegrationNotFound
	}
	return r.blobs[i.ID], nil
}

func (r *fakeIntegrationRepo) ListByUserID(_ context.Context, userID string) ([]models.Integration, error) {
	list := []models.Integration{}
	for _, i := range r.items {
		if i.UserID == userID {
			list = append(list, i)
		}
	}
	return list, nil
}

// ListInUse returns every integration; the fake has no widgets to check
func (r *fakeIntegrationRepo) ListInUse(context.Context) ([]models.Integration, error) {
	list := []models.Integration{}
	for _, i := range r.items {
		if !r.unused[i.ID] {
			list = append(list, i)
		}
	}
	return list, nil
}

func (r *fakeIntegrationRepo) Update(_ context.Context, i *models.Integration, blob []byte) error {
	if _, err := r.get(i.ID, i.UserID); err != nil {
		return err
	}
	i.HasCredentials = blob != nil
	r.items[i.ID], r.blobs[i.ID] = *i, blob
	return nil
}

func (r *fakeIntegrationRepo) UpdateTestResult(_ context.Context, integration *models.Integration, _ []byte, ok bool, lastError *string) error {
	i, err := r.get(integration.ID, integration.UserID)
	if err != nil {
		return err
	}
	now := time.Now()
	i.LastTestAt, i.LastTestOK, i.LastError = &now, &ok, lastError
	r.items[i.ID] = i
	return nil
}

func (r *fakeIntegrationRepo) Delete(_ context.Context, id, userID string) error {
	if _, err := r.get(id, userID); err != nil {
		return err
	}
	delete(r.items, id)
	return nil
}

func newTestIntegrationService(t *testing.T) (*IntegrationService, *fakeIntegrationRepo) {
	t.Helper()
	cipher, err := utils.NewCipher(bytes.Repeat([]byte{9}, 32))
	require.NoError(t, err)
	repo := newFakeIntegrationRepo()
	return NewIntegrationService(repo, cipher, ""), repo
}

// pingServer accepts /ping only with the right API key
func pingServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" && r.URL.Query().Get("apikey") == testSecret {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	return server
}

func apiKeyRequest(baseURL string) *models.IntegrationRequest {
	return &models.IntegrationRequest{
		Kind:        "svc-fake",
		Name:        "Fake",
		BaseURL:     baseURL,
		AuthType:    models.IntegrationAuthAPIKey,
		Credentials: &models.IntegrationCredentials{APIKey: testSecret},
	}
}

func decryptStored(t *testing.T, svc *IntegrationService, repo *fakeIntegrationRepo, id string) models.IntegrationCredentials {
	t.Helper()
	creds, err := svc.decryptCredentials(repo.blobs[id], id)
	require.NoError(t, err)
	return creds
}

func TestIntegrationService_CreateEncryptsCredentials(t *testing.T) {
	svc, repo := newTestIntegrationService(t)

	req := apiKeyRequest("http://192.168.1.10:8989/")
	req.Credentials.Password = "not-for-api-key-auth"
	integration, err := svc.Create(context.Background(), "user-1", false, req)
	require.NoError(t, err)

	assert.True(t, integration.HasCredentials)
	assert.Equal(t, "http://192.168.1.10:8989", integration.BaseURL, "trailing slash is stripped")
	assert.True(t, integration.VerifyTLS, "verify_tls defaults to true")
	assert.Equal(t, defaultRefreshSeconds, integration.RefreshSeconds)
	assert.JSONEq(t, `{}`, string(integration.Options))

	blob := repo.blobs[integration.ID]
	assert.NotContains(t, string(blob), testSecret, "credentials must be encrypted at rest")
	assert.Equal(t, models.IntegrationCredentials{APIKey: testSecret}, decryptStored(t, svc, repo, integration.ID),
		"only the fields of the auth type are stored")
}

func TestIntegrationService_AuthNoneStoresNoBlob(t *testing.T) {
	svc, repo := newTestIntegrationService(t)

	integration, err := svc.Create(context.Background(), "user-1", false, &models.IntegrationRequest{
		Kind: "svc-fake", Name: "Open", BaseURL: "http://10.0.0.5", AuthType: models.IntegrationAuthNone,
		Credentials: &models.IntegrationCredentials{APIKey: "ignored"},
	})
	require.NoError(t, err)
	assert.False(t, integration.HasCredentials)
	assert.Nil(t, repo.blobs[integration.ID])
}

// Postgres refuses a lone surrogate escape in JSONB; Go reads it leniently
func TestIntegrationService_OptionsAreStoredAsParsed(t *testing.T) {
	svc, _ := newTestIntegrationService(t)

	integration, err := svc.Create(context.Background(), "user-1", false, &models.IntegrationRequest{
		Kind: "svc-fake", Name: "Open", BaseURL: "http://10.0.0.5", AuthType: models.IntegrationAuthNone,
		Options: json.RawMessage(`{"node": "pve\ud800"}`),
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"node":"pve\ufffd"}`, string(integration.Options))
	assert.NotContains(t, string(integration.Options), `\ud800`)
}

func TestIntegrationService_DefaultAuthTypeIsFirstOfKind(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	req := apiKeyRequest("http://10.0.0.5")
	req.AuthType = ""

	integration, err := svc.Create(context.Background(), "user-1", false, req)
	require.NoError(t, err)
	assert.Equal(t, models.IntegrationAuthAPIKey, integration.AuthType)
}

func TestIntegrationService_Validation(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	five, big := 5, 100000

	type validationCase struct {
		mutate func(r *models.IntegrationRequest)
		want   string
	}
	cases := map[string]validationCase{
		"unknown kind":          {func(r *models.IntegrationRequest) { r.Kind = "nope" }, "Unknown integration kind"},
		"missing kind":          {func(r *models.IntegrationRequest) { r.Kind = "" }, "Unknown integration kind"},
		"missing name":          {func(r *models.IntegrationRequest) { r.Name = "  " }, "Name is required"},
		"name too long":         {func(r *models.IntegrationRequest) { r.Name = strings.Repeat("a", 101) }, "100 characters"},
		"missing base url":      {func(r *models.IntegrationRequest) { r.BaseURL = "" }, "Base URL is required"},
		"non-http scheme":       {func(r *models.IntegrationRequest) { r.BaseURL = "ftp://nas.lan" }, "Invalid base URL"},
		"cloud metadata host":   {func(r *models.IntegrationRequest) { r.BaseURL = "http://169.254.169.254" }, "cloud metadata"},
		"credentials in url":    {func(r *models.IntegrationRequest) { r.BaseURL = "http://admin:hunter2@nas.lan" }, "must not contain credentials"},
		"query in url":          {func(r *models.IntegrationRequest) { r.BaseURL = "http://nas.lan/?apikey=x" }, "query or fragment"},
		"unsupported auth type": {func(r *models.IntegrationRequest) { r.AuthType = models.IntegrationAuthToken }, "not supported"},
		"unknown auth type":     {func(r *models.IntegrationRequest) { r.AuthType = "oauth" }, "not supported"},
		"refresh too low":       {func(r *models.IntegrationRequest) { r.RefreshSeconds = &five }, "Refresh interval"},
		"refresh too high":      {func(r *models.IntegrationRequest) { r.RefreshSeconds = &big }, "Refresh interval"},
		"options not object":    {func(r *models.IntegrationRequest) { r.Options = json.RawMessage(`[1,2]`) }, "JSON object"},
		"options too large": {func(r *models.IntegrationRequest) {
			r.Options = json.RawMessage(`{"a":"` + strings.Repeat("x", 17000) + `"}`)
		}, "too large"},
		"missing credentials": {func(r *models.IntegrationRequest) { r.Credentials = nil }, "Credentials are required"},
		"empty api key": {func(r *models.IntegrationRequest) {
			r.Credentials = &models.IntegrationCredentials{APIKey: "  "}
		}, "API key is required"},
		"basic without username": {func(r *models.IntegrationRequest) {
			r.AuthType = models.IntegrationAuthBasic
			r.Credentials = &models.IntegrationCredentials{Password: "pw"}
		}, "Username is required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := apiKeyRequest("http://nas.lan:8989")
			tc.mutate(req)
			_, err := svc.Create(context.Background(), "user-1", false, req)
			var vErr *ValidationError
			require.True(t, errors.As(err, &vErr), "expected ValidationError, got %v", err)
			assert.Contains(t, vErr.Message, tc.want)
		})
	}
}

func TestIntegrationService_Options(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	ctx := context.Background()
	request := func(options string) *models.IntegrationRequest {
		return &models.IntegrationRequest{Kind: "svc-options", Name: "Options", BaseURL: "http://10.0.0.5", Options: json.RawMessage(options)}
	}

	for options, want := range map[string]string{
		``:                   "Site is required",
		`{"site":"  "}`:      "Site is required",
		`{"site":"toolong"}`: "Site must be 5 characters or less",
		`{"site":5}`:         "Site must be text",
		`{"site":"a\nb"}`:    "Site is not valid",
		`{"site":["a"]}`:     "Site must be text",
		`["site"]`:           "Options must be a JSON object",
		`{"site":"` + strings.Repeat("a", 17000) + `"}`: "Options are too large",
		`{"site":"a","entity":"Sensor"}`:                "Entity is not valid; it looks like sensor.temp",
		`{"site":"a","zzz":"1","b":"1"}`:                `Options has no option "b"`,
		`{"site":"a","limit":"ten"}`:                    "Limit is not valid",
		`{"site":"a","limit":10}`:                       "Limit must be text",
	} {
		_, err := svc.Create(ctx, "user-1", false, request(options))
		var vErr *ValidationError
		require.True(t, errors.As(err, &vErr), "%s: expected ValidationError, got %v", options, err)
		assert.Equal(t, want, vErr.Message, options)
	}

	// An option the kind does not declare is refused
	req := apiKeyRequest("http://nas.lan")
	req.Options = json.RawMessage(`{"site":"home"}`)
	_, err := svc.Create(ctx, "user-1", false, req)
	assert.ErrorContains(t, err, `Fake has no option "site"`)

	// Stored trimmed, without the empty ones
	created, err := svc.Create(ctx, "user-1", false, request(`{"site":" home ","entity":""}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"site":"home"}`, string(created.Options))

	// Postgres hands JSONB back in its own form: a space after : and , keys
	// by length, characters unescaped, numbers as written. That is no change.
	for _, c := range []struct {
		stored, sent string
		changed      bool
	}{
		{`{"site": "home", "entity": "a.b"}`, `{"entity":"a.b","site":"home"}`, false},
		{`{"site": "a&b <é>"}`, `{"site":"a\u0026b \u003c\u00e9\u003e"}`, false},
		{`{}`, `{}`, false},
		{`{"days": 1000, "ratio": 1.0}`, `{"days":1e3,"ratio":1}`, false}, // rows from before options were text
		{`{"site": "home", "entity": "a.b"}`, `{"site":"work"}`, true},
		{`{"site": "home"}`, `{"site":"Home"}`, true},
		{`{"site": "home"}`, `{}`, true},
		{`{"days": 1}`, `{"days":"1"}`, true},
	} {
		before := models.Integration{Options: json.RawMessage(c.stored)}
		after := models.Integration{Options: json.RawMessage(c.sent)}
		assert.Equal(t, c.changed, connectionChanged(&before, &after), "%s to %s", c.stored, c.sent)
	}

	// Omitted options are kept
	updated, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Name: "Renamed"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"site":"home"}`, string(updated.Options))
	updated, err = svc.Update(ctx, created.ID, "user-1", false, request(`{"site":"work","entity":"sensor.temp"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"site":"work","entity":"sensor.temp"}`, string(updated.Options))

	// Clearing a required option on update is refused
	_, err = svc.Update(ctx, created.ID, "user-1", false, request(`{}`))
	assert.ErrorContains(t, err, "Site is required")
}

func TestIntegrationService_NullOptionsAreIgnored(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	req := apiKeyRequest("http://nas.lan")
	req.Options = json.RawMessage(`null`)

	integration, err := svc.Create(context.Background(), "user-1", false, req)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(integration.Options))
}

func TestIntegrationService_UpdateKeepsCredentialsWhenOmitted(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)
	blobBefore := repo.blobs[created.ID]

	updated, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Name: "Renamed"})
	require.NoError(t, err)

	assert.Equal(t, "Renamed", updated.Name)
	assert.Equal(t, "http://nas.lan", updated.BaseURL, "empty fields keep stored values")
	assert.True(t, updated.HasCredentials)
	assert.Equal(t, blobBefore, repo.blobs[created.ID], "credentials untouched")
}

// Stored credentials stay with the app they were entered for: an update that
// sends the integration to another host or port has to bring them along.
func TestIntegrationService_UpdateToAnotherServiceNeedsCredentials(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)
	blobBefore := repo.blobs[created.ID]

	for _, elsewhere := range []string{"http://collector.example", "http://nas.lan:8080", "https://nas.lan:8443"} {
		_, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{BaseURL: elsewhere})
		assert.ErrorContains(t, err, "enter the credentials again", elsewhere)
	}
	stored, err := svc.Get(ctx, created.ID, "user-1")
	require.NoError(t, err)
	assert.Equal(t, "http://nas.lan", stored.BaseURL)
	assert.Equal(t, blobBefore, repo.blobs[created.ID], "credentials untouched")

	// The same app at another path, or its https upgrade, keeps them
	for _, same := range []string{"http://nas.lan/sonarr", "https://nas.lan"} {
		updated, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{BaseURL: same})
		require.NoError(t, err, same)
		assert.Equal(t, same, updated.BaseURL)
		assert.Equal(t, blobBefore, repo.blobs[created.ID])
	}

	// With the credentials entered again, anywhere
	moved, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{
		BaseURL:     "http://other.lan",
		Credentials: &models.IntegrationCredentials{APIKey: "key-of-the-other-app"},
	})
	require.NoError(t, err)
	assert.Equal(t, "http://other.lan", moved.BaseURL)
	assert.Equal(t, "key-of-the-other-app", decryptStored(t, svc, repo, created.ID).APIKey)

	// Nothing to protect without authentication
	open, err := svc.Create(ctx, "user-1", false, &models.IntegrationRequest{
		Kind: "svc-fake", Name: "Open", BaseURL: "http://10.0.0.5", AuthType: models.IntegrationAuthNone,
	})
	require.NoError(t, err)
	_, err = svc.Update(ctx, open.ID, "user-1", false, &models.IntegrationRequest{BaseURL: "http://10.0.0.6"})
	require.NoError(t, err)
}

func TestIntegrationService_UpdateReplacesAndClearsCredentials(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)

	_, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{
		Credentials: &models.IntegrationCredentials{APIKey: "new-key"},
	})
	require.NoError(t, err)
	assert.Equal(t, "new-key", decryptStored(t, svc, repo, created.ID).APIKey)

	updated, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{AuthType: models.IntegrationAuthNone})
	require.NoError(t, err)
	assert.False(t, updated.HasCredentials)
	assert.Nil(t, repo.blobs[created.ID])
}

func TestIntegrationService_UpdateClearsStaleTestResult(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	server := pingServer(t)
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest(server.URL))
	require.NoError(t, err)
	_, err = svc.TestSaved(ctx, created.ID, "user-1")
	require.NoError(t, err)

	renamed, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Name: "Renamed"})
	require.NoError(t, err)
	assert.NotNil(t, renamed.LastTestOK, "a rename keeps the test result")

	moved, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{
		BaseURL:     "http://10.0.0.99",
		Credentials: apiKeyRequest("").Credentials, // another host: entered again
	})
	require.NoError(t, err)
	assert.Nil(t, moved.LastTestOK, "a new URL invalidates the test result")
	assert.Nil(t, moved.LastTestAt)
	assert.Nil(t, repo.items[created.ID].LastTestOK)

	// Without credentials (auth type none) the same holds
	open, err := svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{BaseURL: server.URL, AuthType: models.IntegrationAuthNone})
	require.NoError(t, err)
	assert.Nil(t, open.LastTestOK, "another auth type invalidates the test result")
	_, err = svc.TestSaved(ctx, created.ID, "user-1")
	require.NoError(t, err)
	renamed, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Name: "Open"})
	require.NoError(t, err)
	assert.NotNil(t, renamed.LastTestOK, "a rename keeps the test result")
	moved, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{BaseURL: "http://10.0.0.98"})
	require.NoError(t, err)
	assert.Nil(t, moved.LastTestOK)
}

func TestIntegrationService_CredentialsAreBoundToTheirIntegration(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	victim, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)
	attacker, err := svc.Create(ctx, "user-2", false, apiKeyRequest("http://attacker.example"))
	require.NoError(t, err)

	// Someone with database access copies the victim's blob to their own row
	repo.blobs[attacker.ID] = repo.blobs[victim.ID]

	result, err := svc.TestSaved(ctx, attacker.ID, "user-2")
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "cannot be decrypted")
}

func TestIntegrationService_UpdateRules(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)

	var vErr *ValidationError

	_, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Kind: "svc-panic"})
	assert.True(t, errors.As(err, &vErr), "kind change must be rejected, got %v", err)

	_, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{AuthType: models.IntegrationAuthBasic})
	assert.True(t, errors.As(err, &vErr), "auth type change needs new credentials, got %v", err)

	_, err = svc.Update(ctx, created.ID, "user-2", false, &models.IntegrationRequest{Name: "Hijack"})
	assert.ErrorIs(t, err, repository.ErrIntegrationNotFound)
}

func TestIntegrationService_TestUnsaved(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	server := pingServer(t)

	result, err := svc.TestUnsaved(context.Background(), false, apiKeyRequest(server.URL))
	require.NoError(t, err)
	assert.True(t, result.OK, "expected success, got %q", result.Error)
	assert.Empty(t, repo.items, "unsaved test must not store anything")

	req := apiKeyRequest(server.URL)
	req.Credentials.APIKey = "wrong"
	result, err = svc.TestUnsaved(context.Background(), false, req)
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "401")
}

func TestIntegrationService_TestErrorsAreRedacted(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	server := pingServer(t)
	deadURL := server.URL
	server.Close() // connection refused: net/http echoes the full URL incl. the key

	result, err := svc.TestUnsaved(context.Background(), false, apiKeyRequest(deadURL))
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "[redacted]")
	assert.NotContains(t, result.Error, testSecret)
	assert.NotContains(t, result.Error, url.QueryEscape(testSecret))
}

func TestIntegrationService_TestRecoversFromPanics(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	req := apiKeyRequest("http://nas.lan")
	req.Kind = "svc-panic"

	result, err := svc.TestUnsaved(context.Background(), false, req)
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "crashed")
}

func TestIntegrationService_TestSavedRecordsResult(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	server := pingServer(t)
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest(server.URL))
	require.NoError(t, err)

	result, err := svc.TestSaved(ctx, created.ID, "user-1")
	require.NoError(t, err)
	assert.True(t, result.OK, "expected success, got %q", result.Error)

	stored := repo.items[created.ID]
	require.NotNil(t, stored.LastTestOK)
	assert.True(t, *stored.LastTestOK)
	assert.Nil(t, stored.LastError)
	assert.NotNil(t, stored.LastTestAt)

	_, err = svc.TestSaved(ctx, created.ID, "user-2")
	assert.ErrorIs(t, err, repository.ErrIntegrationNotFound)
}

func TestIntegrationService_TestSavedWithWrongKey(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	created, err := svc.Create(ctx, "user-1", false, apiKeyRequest("http://nas.lan"))
	require.NoError(t, err)

	// Simulate a lost ENCRYPTION_KEY: same data, different key
	otherCipher, err := utils.NewCipher(bytes.Repeat([]byte{7}, 32))
	require.NoError(t, err)
	svc.cipher = otherCipher

	result, err := svc.TestSaved(ctx, created.ID, "user-1")
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "ENCRYPTION_KEY")
	require.NotNil(t, repo.items[created.ID].LastError)
}

func TestRedactSecrets(t *testing.T) {
	creds := models.IntegrationCredentials{APIKey: "a/b c", Username: "admin", Password: "p@ss", Token: "tok"}
	msg := redactSecrets("key a/b c, query a%2Fb+c, path a%2Fb%20c, pw p%40ss, token tok, user admin", creds)

	for _, leaked := range []string{"a/b c", "a%2Fb+c", "a%2Fb%20c", "p%40ss", "tok"} {
		assert.NotContains(t, msg, leaked)
	}
	assert.Contains(t, msg, "user admin", "usernames are not secret")

	header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("admin:p@ss"))
	assert.NotContains(t, redactSecrets(header, creds), "YWRtaW46cEBzcw==")
}

func dockerRequest(baseURL string) *models.IntegrationRequest {
	return &models.IntegrationRequest{Kind: "docker", Name: "Docker", BaseURL: baseURL, AuthType: models.IntegrationAuthNone}
}

func TestIntegrationService_AdminOnlyKind(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	ctx := context.Background()

	kinds := func(isAdmin bool) []string {
		var out []string
		for _, meta := range svc.Kinds(isAdmin) {
			out = append(out, meta.Kind)
		}
		return out
	}
	assert.NotContains(t, kinds(false), "docker")
	assert.Contains(t, kinds(true), "docker")

	_, err := svc.Create(ctx, "user-1", false, dockerRequest("http://socket-proxy.lan:2375"))
	assert.ErrorContains(t, err, "Only admins can set up Docker integrations")
	_, err = svc.TestUnsaved(ctx, false, dockerRequest("http://socket-proxy.lan:2375"))
	assert.ErrorContains(t, err, "Only admins")

	created, err := svc.Create(ctx, "user-1", true, dockerRequest("http://socket-proxy.lan:2375"))
	require.NoError(t, err)
	_, err = svc.Update(ctx, created.ID, "user-1", false, &models.IntegrationRequest{Name: "Mine now"})
	assert.ErrorContains(t, err, "Only admins")
}

func TestIntegrationService_DockerSocket(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	ctx := context.Background()

	_, err := svc.Create(ctx, "user-1", true, dockerRequest("unix:///var/run/docker.sock"))
	assert.ErrorContains(t, err, "Set DOCKER_SOCKET=/var/run/docker.sock")

	svc.dockerSocket = "/var/run/docker.sock"
	_, err = svc.Create(ctx, "user-1", true, dockerRequest("unix:///etc/other.sock"))
	assert.ErrorContains(t, err, "Only the socket in DOCKER_SOCKET can be used: unix:///var/run/docker.sock")
	_, err = svc.Create(ctx, "user-1", true, &models.IntegrationRequest{Kind: "svc-fake", Name: "F", BaseURL: "unix:///var/run/docker.sock", AuthType: models.IntegrationAuthNone})
	assert.ErrorContains(t, err, "can't use a unix socket")

	created, err := svc.Create(ctx, "user-1", true, dockerRequest("unix:///var/run/docker.sock"))
	require.NoError(t, err)
	assert.Equal(t, "unix:///var/run/docker.sock", created.BaseURL)
	conn, err := svc.Conn(ctx, created)
	require.NoError(t, err)
	assert.Equal(t, socketBaseURL, conn.BaseURL)

	// Changed or unset later: the stored socket is no longer used
	svc.dockerSocket = "/run/docker.sock"
	_, err = svc.Conn(ctx, created)
	assert.ErrorContains(t, err, "change the URL to unix:///run/docker.sock")
	svc.dockerSocket = ""
	_, err = svc.Conn(ctx, created)
	assert.ErrorContains(t, err, "allows no socket")
}

// A key is never sent over the socket: not on create, and not when only
// the URL of an API key integration changes
func TestIntegrationService_DockerSocketTakesNoKey(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	svc.dockerSocket = "/var/run/docker.sock"
	ctx := context.Background()
	withKey := dockerRequest("https://portainer.lan:9443/api/endpoints/1/docker")
	withKey.AuthType = models.IntegrationAuthAPIKey
	withKey.Credentials = &models.IntegrationCredentials{APIKey: testSecret}

	created, err := svc.Create(ctx, "user-1", true, withKey)
	require.NoError(t, err)
	_, err = svc.Update(ctx, created.ID, "user-1", true, &models.IntegrationRequest{BaseURL: "unix:///var/run/docker.sock"})
	assert.ErrorContains(t, err, "takes no credentials")

	withKey.BaseURL = "unix:///var/run/docker.sock"
	_, err = svc.Create(ctx, "user-1", true, withKey)
	assert.ErrorContains(t, err, "takes no credentials")

	// Switching to none in the same update is fine and drops the key
	updated, err := svc.Update(ctx, created.ID, "user-1", true, &models.IntegrationRequest{BaseURL: "unix:///var/run/docker.sock", AuthType: models.IntegrationAuthNone})
	require.NoError(t, err)
	assert.False(t, updated.HasCredentials)
}

// Portainer proxies the Docker API under a sub path, wants an access token
// and often has a self-signed certificate
func TestIntegrationService_DockerThroughPortainer(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("unexpected method %s", r.Method)
		case r.Header.Get("X-API-Key") != testSecret:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/api/endpoints/1/docker/version":
			fmt.Fprint(w, `{"ApiVersion":"1.47"}`)
		case r.URL.Path == "/api/endpoints/1/docker/containers/json":
			fmt.Fprint(w, `[{"Id":"1","Names":["/web"],"State":"running"}]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	verifyTLS := false
	request := func(apiKey string) *models.IntegrationRequest {
		return &models.IntegrationRequest{
			Kind:        "docker",
			Name:        "Portainer",
			BaseURL:     server.URL + "/api/endpoints/1/docker/", // trailing slash is dropped
			AuthType:    models.IntegrationAuthAPIKey,
			Credentials: &models.IntegrationCredentials{APIKey: apiKey},
			VerifyTLS:   &verifyTLS,
		}
	}

	_, err := svc.Create(ctx, "user-1", false, request(testSecret))
	assert.ErrorContains(t, err, "Only admins")
	noKey := request(testSecret)
	noKey.Credentials = nil
	_, err = svc.Create(ctx, "user-1", true, noKey)
	assert.ErrorContains(t, err, "Credentials are required")

	created, err := svc.Create(ctx, "user-1", true, request(testSecret))
	require.NoError(t, err)
	assert.Equal(t, server.URL+"/api/endpoints/1/docker", created.BaseURL)
	assert.Equal(t, testSecret, decryptStored(t, svc, repo, created.ID).APIKey)

	result, err := svc.TestSaved(ctx, created.ID, "user-1")
	require.NoError(t, err)
	assert.True(t, result.OK, "expected success, got %q", result.Error)
	payload, err := svc.Fetch(ctx, created)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"running": 1, "stopped": 0, "total": 1}, payload.KPIs)

	result, err = svc.TestUnsaved(ctx, true, request("wrong"))
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "credentials were rejected")

	// The self-signed certificate is only accepted with verify_tls off
	verify := request(testSecret)
	verify.VerifyTLS = nil
	result, err = svc.TestUnsaved(ctx, true, verify)
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "certificate")
	assert.NotContains(t, result.Error, testSecret)
}

// sessionKind keeps a session and reports when it is closed
type sessionKind struct{ fakeKind }

func (sessionKind) Kind() string { return "svc-session" }
func (sessionKind) Fetch(_ context.Context, conn *integrations.Conn) (*integrations.Payload, error) {
	conn.State.Set("sid", "s-1")
	return &integrations.Payload{}, nil
}
func (sessionKind) Close(_ context.Context, conn *integrations.Conn) error {
	sid, _ := conn.State.Get("sid")
	closedSessions <- sid + " at " + conn.BaseURL
	return nil
}

// closedSessions gets a line per Close; it is written from the background
var closedSessions = make(chan string, 10)

func init() { integrations.Register(sessionKind{}) }

func TestIntegrationService_SessionIsClosed(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	ctx := context.Background()
	req := apiKeyRequest("http://app.lan")
	req.Kind = "svc-session"
	closed := func() string {
		select {
		case line := <-closedSessions:
			return line
		case <-time.After(2 * time.Second):
			return "nothing closed"
		}
	}

	// Never fetched: no session to close
	quiet, err := svc.Create(ctx, "user-1", false, req)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, quiet.ID, "user-1"))
	assert.Empty(t, closedSessions)

	busy, err := svc.Create(ctx, "user-1", false, req)
	require.NoError(t, err)
	_, err = svc.Fetch(ctx, busy)
	require.NoError(t, err)

	// Moving it logs out at the old address
	_, err = svc.Update(ctx, busy.ID, "user-1", false, &models.IntegrationRequest{BaseURL: "http://new.lan", Credentials: req.Credentials})
	require.NoError(t, err)
	assert.Equal(t, "s-1 at http://app.lan", closed())

	moved, err := svc.Get(ctx, busy.ID, "user-1")
	require.NoError(t, err)
	_, err = svc.Fetch(ctx, moved)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, busy.ID, "user-1"))
	assert.Equal(t, "s-1 at http://new.lan", closed())
}

func TestIntegrationService_DockerOverHTTPIsReadOnly(t *testing.T) {
	svc, _ := newTestIntegrationService(t)
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
	}))
	defer server.Close()

	conn, err := svc.newConn(&models.Integration{Kind: "docker", BaseURL: server.URL}, models.IntegrationCredentials{APIKey: "ptr_token"}, &integrations.State{})
	require.NoError(t, err)
	defer conn.Client.CloseIdleConnections()

	resp, err := conn.Client.Get(conn.BaseURL + "/version")
	require.NoError(t, err)
	resp.Body.Close()
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPut} {
		req, err := http.NewRequest(method, conn.BaseURL+"/containers/x/stop", strings.NewReader("{}"))
		require.NoError(t, err)
		_, err = conn.Client.Do(req)
		assert.ErrorContains(t, err, method+" requests are not allowed")
	}
	assert.Equal(t, []string{http.MethodGet}, methods, "nothing but the GET left the process")

	// Other kinds keep a full client (logins are POSTs)
	conn, err = svc.newConn(&models.Integration{Kind: "svc-fake", BaseURL: server.URL}, models.IntegrationCredentials{}, &integrations.State{})
	require.NoError(t, err)
	resp, err = conn.Client.Post(conn.BaseURL+"/login", "text/plain", strings.NewReader(""))
	require.NoError(t, err)
	resp.Body.Close()
}

// A poll that began before the address changed can store its session after
// that. It stays with the connection it was opened for.
func TestIntegrationService_SessionStaysWithItsConnection(t *testing.T) {
	svc, repo := newTestIntegrationService(t)
	ctx := context.Background()
	stored, err := svc.Create(ctx, "u1", true, apiKeyRequest("http://192.168.1.10:8080"))
	require.NoError(t, err)
	home := *stored
	conn, err := svc.Conn(ctx, &home)
	require.NoError(t, err)
	conn.State.Set("sid", "home-session")
	again, err := svc.Conn(ctx, &home)
	require.NoError(t, err)
	sid, _ := again.State.Get("sid")
	assert.Equal(t, "home-session", sid)

	for name, change := range map[string]func(*models.Integration, []byte) []byte{
		"address": func(i *models.Integration, blob []byte) []byte { i.BaseURL = "http://192.168.1.66:8080"; return blob },
		"credentials": func(i *models.Integration, _ []byte) []byte {
			blob, err := svc.encryptCredentials(&models.IntegrationCredentials{APIKey: "other"}, i.ID)
			require.NoError(t, err)
			return blob
		},
	} {
		t.Run(name, func(t *testing.T) {
			moved := home
			blob := change(&moved, repo.blobs[home.ID])
			require.NoError(t, repo.Update(ctx, &moved, blob))
			conn, err := svc.Conn(ctx, &moved)
			require.NoError(t, err)
			_, found := conn.State.Get("sid")
			assert.False(t, found)
		})
	}
}
