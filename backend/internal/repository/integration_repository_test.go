package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestIntegration(t *testing.T, repo *IntegrationRepository, userID, name string, creds []byte) *models.Integration {
	t.Helper()
	integration := &models.Integration{
		UserID:         userID,
		Kind:           "sonarr",
		Name:           name,
		BaseURL:        "http://192.168.1.10:8989",
		AuthType:       models.IntegrationAuthAPIKey,
		VerifyTLS:      true,
		Options:        json.RawMessage(`{"days":7}`),
		RefreshSeconds: 30,
	}
	if err := repo.Create(context.Background(), integration, creds, 50); err != nil {
		t.Fatalf("Failed to create integration: %v", err)
	}
	return integration
}

func TestIntegrationRepository_CreateAndGet(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	created := createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", []byte{0x01, 0x02})
	if created.ID == "" || created.CreatedAt.IsZero() || !created.HasCredentials {
		t.Fatalf("Create did not fill ID/CreatedAt/HasCredentials: %+v", created)
	}

	got, err := repo.GetByID(ctx, created.ID, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByID returned error: %v", err)
	}
	if got.Name != "Sonarr" || got.Kind != "sonarr" || got.AuthType != models.IntegrationAuthAPIKey ||
		!got.VerifyTLS || got.RefreshSeconds != 30 || !got.HasCredentials {
		t.Errorf("unexpected integration: %+v", got)
	}
	// JSONB keeps the value, not the spelling
	assert.JSONEq(t, `{"days":7}`, string(got.Options), "expected options to round trip")
	if got.LastTestAt != nil || got.LastTestOK != nil || got.LastError != nil {
		t.Errorf("expected no test result yet, got %+v", got)
	}
}

func TestIntegrationRepository_Credentials(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	withCreds := createTestIntegration(t, repo, testutil.ID("user-1"), "With", []byte{0xde, 0xad})
	blob, err := repo.GetCredentials(ctx, withCreds)
	if err != nil || !bytes.Equal(blob, []byte{0xde, 0xad}) {
		t.Errorf("expected stored blob, got %x (err %v)", blob, err)
	}

	// Read before the integration was sent to another address
	moved := *withCreds
	moved.BaseURL = "http://elsewhere.lan"
	if _, err := repo.GetCredentials(ctx, &moved); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("expected no credentials for another address, got %v", err)
	}

	without := createTestIntegration(t, repo, testutil.ID("user-1"), "Without", nil)
	if without.HasCredentials {
		t.Error("expected HasCredentials false for nil blob")
	}
	got, err := repo.GetByID(ctx, without.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if got.HasCredentials {
		t.Error("nil blob must be stored as NULL, not an empty value")
	}
	blob, err = repo.GetCredentials(ctx, without)
	if err != nil || blob != nil {
		t.Errorf("expected nil blob, got %x (err %v)", blob, err)
	}
}

func TestIntegrationRepository_ListByUserID(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))

	createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", nil)
	createTestIntegration(t, repo, testutil.ID("user-1"), "Radarr", nil)
	createTestIntegration(t, repo, testutil.ID("user-2"), "Other", nil)

	list, err := repo.ListByUserID(context.Background(), testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("ListByUserID returned error: %v", err)
	}
	if len(list) != 2 || list[0].Name != "Radarr" || list[1].Name != "Sonarr" {
		t.Errorf("expected [Radarr Sonarr] for user-1, got %+v", list)
	}

	empty, err := repo.ListByUserID(context.Background(), testutil.ID("nobody"))
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("expected empty non-nil list, got %v (err %v)", empty, err)
	}
}

func TestIntegrationRepository_Update(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	integration := createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", []byte{0x01})
	integration.Name = "Sonarr 4K"
	integration.BaseURL = "https://sonarr.lan"
	integration.AuthType = models.IntegrationAuthNone
	integration.VerifyTLS = false
	integration.Options = json.RawMessage(`{"days":14}`)
	integration.RefreshSeconds = 120

	if err := repo.Update(ctx, integration, nil); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	if integration.HasCredentials {
		t.Error("expected nil blob to clear HasCredentials")
	}

	got, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if got.Name != "Sonarr 4K" || got.BaseURL != "https://sonarr.lan" || got.AuthType != models.IntegrationAuthNone ||
		got.VerifyTLS || got.RefreshSeconds != 120 || got.HasCredentials {
		t.Errorf("update not persisted: %+v", got)
	}
	assert.JSONEq(t, `{"days":14}`, string(got.Options), "update not persisted")
}

func TestIntegrationRepository_UpdateTestResult(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	integration := createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", nil)
	msg := "connection refused"
	if err := repo.UpdateTestResult(ctx, integration, nil, false, &msg); err != nil {
		t.Fatalf("UpdateTestResult returned error: %v", err)
	}

	got, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if got.LastTestAt == nil || got.LastTestOK == nil || *got.LastTestOK || got.LastError == nil || *got.LastError != msg {
		t.Errorf("test result not persisted: %+v", got)
	}

	if err := repo.UpdateTestResult(ctx, integration, nil, true, nil); err != nil {
		t.Fatalf("UpdateTestResult returned error: %v", err)
	}
	got, err = repo.GetByID(ctx, integration.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if !*got.LastTestOK || got.LastError != nil {
		t.Errorf("expected success to clear last_error: %+v", got)
	}

	// Update writes the test result as given: kept when set, cleared when nil
	if err := repo.Update(ctx, got, nil); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	kept, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if kept.LastTestOK == nil || kept.LastTestAt == nil {
		t.Errorf("expected Update to keep the test result: %+v", kept)
	}
	kept.LastTestAt, kept.LastTestOK = nil, nil
	if err := repo.Update(ctx, kept, nil); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	cleared, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	if cleared.LastTestOK != nil || cleared.LastTestAt != nil {
		t.Errorf("expected Update to clear the test result: %+v", cleared)
	}

	// The result of a test that ran while the address changed
	tested := *cleared
	cleared.BaseURL = "http://192.168.1.66:8989"
	require.NoError(t, repo.Update(ctx, cleared, nil))
	assert.ErrorIs(t, repo.UpdateTestResult(ctx, &tested, nil, true, nil), ErrIntegrationNotFound)

	// ... or while the credentials did
	require.NoError(t, repo.Update(ctx, cleared, []byte("new")))
	assert.ErrorIs(t, repo.UpdateTestResult(ctx, cleared, []byte("old"), true, nil), ErrIntegrationNotFound)
	assert.NoError(t, repo.UpdateTestResult(ctx, cleared, []byte("new"), true, nil))
}

func TestIntegrationRepository_OwnershipIsEnforced(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	integration := createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", []byte{0x01})

	if _, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-2")); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("GetByID: expected ErrIntegrationNotFound, got %v", err)
	}
	other := *integration
	other.UserID = testutil.ID("user-2")
	if _, err := repo.GetCredentials(ctx, &other); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("GetCredentials: expected ErrIntegrationNotFound, got %v", err)
	}
	if err := repo.Update(ctx, &other, nil); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("Update: expected ErrIntegrationNotFound, got %v", err)
	}
	if err := repo.UpdateTestResult(ctx, &other, nil, true, nil); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("UpdateTestResult: expected ErrIntegrationNotFound, got %v", err)
	}
	if err := repo.Delete(ctx, integration.ID, testutil.ID("user-2")); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("Delete: expected ErrIntegrationNotFound, got %v", err)
	}

	// Still intact for the owner
	if _, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1")); err != nil {
		t.Errorf("owner lost access: %v", err)
	}
}

func TestIntegrationRepository_Delete(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	integration := createTestIntegration(t, repo, testutil.ID("user-1"), "Sonarr", nil)
	if err := repo.Delete(ctx, integration.ID, testutil.ID("user-1")); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	if _, err := repo.GetByID(ctx, integration.ID, testutil.ID("user-1")); !errors.Is(err, ErrIntegrationNotFound) {
		t.Errorf("expected ErrIntegrationNotFound after delete, got %v", err)
	}
}

func TestIntegrationRepository_LimitReached(t *testing.T) {
	repo := NewIntegrationRepository(setupTestDB(t))
	ctx := context.Background()

	for range 2 {
		if err := repo.Create(ctx, &models.Integration{UserID: testutil.ID("user-1"), Kind: "k", Name: "n", BaseURL: "http://x", AuthType: "none", RefreshSeconds: 60}, nil, 2); err != nil {
			t.Fatalf("Create under limit returned error: %v", err)
		}
	}
	err := repo.Create(ctx, &models.Integration{UserID: testutil.ID("user-1"), Kind: "k", Name: "n", BaseURL: "http://x", AuthType: "none", RefreshSeconds: 60}, nil, 2)
	if !errors.Is(err, ErrIntegrationLimitReached) {
		t.Errorf("expected ErrIntegrationLimitReached, got %v", err)
	}

	list, err := repo.ListByUserID(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	if len(list) != 2 {
		t.Errorf("rejected create must roll back, found %d rows", len(list))
	}
}

func TestIntegrationRepository_ListInUse(t *testing.T) {
	db := setupTestDB(t)
	repo := NewIntegrationRepository(db)
	ctx := context.Background()
	used := createTestIntegration(t, repo, testutil.ID("user-1"), "Used", nil)
	usedByService := createTestIntegration(t, repo, testutil.ID("user-1"), "Service", nil)
	usedByDisabled := createTestIntegration(t, repo, testutil.ID("user-2"), "Disabled widget", nil)
	createTestIntegration(t, repo, testutil.ID("user-1"), "Unused", nil)
	widgets := NewWidgetRepository(db)
	widget := func(owner string, integration *models.Integration, enabled bool) {
		t.Helper()
		w := newTestWidget(owner, "sonarr")
		if integration != nil {
			w.IntegrationID = &integration.ID
		}
		w.Enabled = enabled
		require.NoError(t, widgets.Create(ctx, w, 10))
	}
	widget(testutil.ID("user-1"), used, true)
	widget(testutil.ID("user-1"), used, true)
	widget(testutil.ID("user-2"), usedByDisabled, false)
	widget(testutil.ID("user-1"), nil, true)
	s1 := addService(t, db, "s1", testutil.ID("user-1"), 0)
	addService(t, db, "s2", testutil.ID("user-1"), 1)
	_, err := db.Exec(`UPDATE services SET integration_id = $1 WHERE id = $2`, usedByService.ID, s1)
	require.NoError(t, err)

	list, err := repo.ListInUse(ctx)
	require.NoError(t, err)
	var ids []string
	for _, i := range list {
		ids = append(ids, i.ID)
	}
	assert.ElementsMatch(t, []string{used.ID, usedByService.ID}, ids)
}
