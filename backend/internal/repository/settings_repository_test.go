package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/nimbus/backend/internal/testutil"
)

// setRegistration stores public_registration_enabled, as the admin settings do
func setRegistration(t *testing.T, db *sql.DB, value string) {
	t.Helper()
	if err := NewSettingsRepository(db).Update(context.Background(), "public_registration_enabled", value, nil); err != nil {
		t.Fatalf("Failed to store setting: %v", err)
	}
}

func TestSettingsRepository_IsPublicRegistrationEnabled_Default(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	repo := NewSettingsRepository(db)

	// No setting in DB — should default to true. The migrations store one.
	if _, err := db.Exec(`DELETE FROM system_settings WHERE key = 'public_registration_enabled'`); err != nil {
		t.Fatalf("Failed to delete setting: %v", err)
	}
	enabled, err := repo.IsPublicRegistrationEnabled(context.Background())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !enabled {
		t.Error("Expected registration to be enabled by default")
	}
}

func TestSettingsRepository_IsPublicRegistrationEnabled_SetTrue(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	setRegistration(t, db, "true")

	repo := NewSettingsRepository(db)

	enabled, err := repo.IsPublicRegistrationEnabled(context.Background())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !enabled {
		t.Error("Expected registration to be enabled")
	}
}

func TestSettingsRepository_IsPublicRegistrationEnabled_SetFalse(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	setRegistration(t, db, "false")

	repo := NewSettingsRepository(db)

	enabled, err := repo.IsPublicRegistrationEnabled(context.Background())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if enabled {
		t.Error("Expected registration to be disabled")
	}
}

func TestSettingsRepository_IsPublicRegistrationEnabled_EnvVarOverride(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	// DB says enabled
	setRegistration(t, db, "true")

	// Env var overrides to disabled
	os.Setenv("DISABLE_PUBLIC_REGISTRATION", "true")
	defer os.Unsetenv("DISABLE_PUBLIC_REGISTRATION")

	repo := NewSettingsRepository(db)

	enabled, err := repo.IsPublicRegistrationEnabled(context.Background())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if enabled {
		t.Error("Expected registration to be disabled by env var override")
	}
}

func TestSettingsRepository_IsPublicRegistrationEnabled_EnvVarNotTrue(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	// DB says enabled
	setRegistration(t, db, "true")

	// Env var set but not "true" — should not override
	os.Setenv("DISABLE_PUBLIC_REGISTRATION", "false")
	defer os.Unsetenv("DISABLE_PUBLIC_REGISTRATION")

	repo := NewSettingsRepository(db)

	enabled, err := repo.IsPublicRegistrationEnabled(context.Background())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !enabled {
		t.Error("Expected registration to remain enabled when env var is not 'true'")
	}
}

func TestSettingsRepository_GetAndUpdate(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	repo := NewSettingsRepository(db)
	ctx := context.Background()

	// Get non-existent setting
	_, err := repo.Get(ctx, "nonexistent")
	if !errors.Is(err, ErrSettingNotFound) {
		t.Fatalf("Expected ErrSettingNotFound for non-existent setting, got %v", err)
	}

	// Create via Update (upsert)
	userID := seedUser(t, db, "admin-1")
	err = repo.Update(ctx, "test_key", "test_value", &userID)
	if err != nil {
		t.Fatalf("Failed to update setting: %v", err)
	}

	// Get created setting
	setting, err := repo.Get(ctx, "test_key")
	if err != nil {
		t.Fatalf("Failed to get setting: %v", err)
	}
	if setting.Value != "test_value" {
		t.Errorf("Expected value 'test_value', got '%s'", setting.Value)
	}

	// Update existing setting
	err = repo.Update(ctx, "test_key", "updated_value", &userID)
	if err != nil {
		t.Fatalf("Failed to update setting: %v", err)
	}

	setting, err = repo.Get(ctx, "test_key")
	if err != nil {
		t.Fatalf("Failed to get updated setting: %v", err)
	}
	if setting.Value != "updated_value" {
		t.Errorf("Expected value 'updated_value', got '%s'", setting.Value)
	}
}

func TestSettingsRepository_GetAll(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()

	repo := NewSettingsRepository(db)
	ctx := context.Background()

	// Empty, without the settings the migrations store
	if _, err := db.Exec(`DELETE FROM system_settings`); err != nil {
		t.Fatalf("Failed to delete settings: %v", err)
	}
	settings, err := repo.GetAll(ctx)
	if err != nil {
		t.Fatalf("Failed to get all settings: %v", err)
	}
	if len(settings) != 0 {
		t.Errorf("Expected 0 settings, got %d", len(settings))
	}

	// Insert two settings
	userID := seedUser(t, db, "admin-1")
	if err := repo.Update(ctx, "key_a", "value_a", &userID); err != nil {
		t.Fatalf("Failed to insert key_a: %v", err)
	}
	if err := repo.Update(ctx, "key_b", "value_b", &userID); err != nil {
		t.Fatalf("Failed to insert key_b: %v", err)
	}

	settings, err = repo.GetAll(ctx)
	if err != nil {
		t.Fatalf("Failed to get all settings: %v", err)
	}
	if len(settings) != 2 {
		t.Errorf("Expected 2 settings, got %d", len(settings))
	}
}
