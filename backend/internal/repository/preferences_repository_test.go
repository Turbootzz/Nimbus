package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Helper functions for creating pointers to string values
func stringPtr(s string) *string {
	return &s
}

func boolPtr(b bool) *bool {
	return &b
}

// Helper function to create NullableString with a value
func nullableString(s string) models.NullableString {
	return models.NullableString{
		Value: stringPtr(s),
		Set:   true,
	}
}

// Helper function to create NullableString representing explicit null
func nullableStringNull() models.NullableString {
	return models.NullableString{
		Value: nil,
		Set:   true,
	}
}

// Helper function to create NullableString representing omitted field
func nullableStringOmitted() models.NullableString {
	return models.NullableString{
		Value: nil,
		Set:   false,
	}
}

// setupPreferencesTestDB has one user, user-1, without preferences
func setupPreferencesTestDB(t *testing.T) *sql.DB {
	db := testutil.DB(t)
	seedUser(t, db, "user-1")
	return db
}

func TestPreferencesRepository_Create(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	lightMode := "light"
	accentColor := "#3B82F6"

	now := time.Now()
	preferences := &models.UserPreferences{
		UserID: testutil.ID("user-1"), ThemeMode: lightMode, ThemeAccentColor: &accentColor,
		OpenInNewTab: true, EnableCardResizing: true, EnableServiceGrouping: true, CardScale: "medium", ViewMode: "grid",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := NewPreferencesRepository(db).Create(context.Background(), preferences); err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	// Verify preferences were created by counting rows
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM user_preferences WHERE user_id = $1", testutil.ID("user-1")).Scan(&count)
	if err != nil {
		t.Fatalf("Failed to count preferences: %v", err)
	}
	if count != 1 {
		t.Errorf("Create() created %d rows, want 1", count)
	}

	// Verify values
	var storedMode, storedColor string
	err = db.QueryRow("SELECT theme_mode, theme_accent_color FROM user_preferences WHERE user_id = $1", testutil.ID("user-1")).Scan(&storedMode, &storedColor)
	if err != nil {
		t.Fatalf("Failed to retrieve created preferences: %v", err)
	}
	if storedMode != lightMode {
		t.Errorf("ThemeMode = %v, want %v", storedMode, lightMode)
	}
	if storedColor != accentColor {
		t.Errorf("ThemeAccentColor = %v, want %v", storedColor, accentColor)
	}
}

func TestPreferencesRepository_GetByUserID(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	// Insert test preferences directly
	accentColor := "#3B82F6"
	background := "https://example.com/bg.jpg"
	_, err := db.Exec(`
		INSERT INTO user_preferences (id, user_id, theme_mode, theme_background, theme_accent_color, created_at, updated_at)
		VALUES ($1, $2, 'dark', $3, $4, $5, $6)
	`, testutil.ID("pref-1"), testutil.ID("user-1"), background, accentColor, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to insert test preferences: %v", err)
	}

	tests := []struct {
		name      string
		userID    string
		wantErr   bool
		expectNil bool
	}{
		{
			name:      "Get existing preferences",
			userID:    testutil.ID("user-1"),
			wantErr:   false,
			expectNil: false,
		},
		{
			name:      "Get non-existent preferences",
			userID:    testutil.ID("user-999"),
			wantErr:   true,
			expectNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preferences, err := repo.GetByUserID(ctx, tt.userID)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
				t.Errorf("GetByUserID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.expectNil && preferences != nil {
				t.Errorf("GetByUserID() expected nil preferences, got %v", preferences)
			}
			if !tt.expectNil && preferences == nil {
				t.Error("GetByUserID() expected preferences, got nil")
			}
			if !tt.expectNil && preferences != nil {
				if preferences.UserID != tt.userID {
					t.Errorf("GetByUserID() UserID = %v, want %v", preferences.UserID, tt.userID)
				}
				if preferences.ThemeMode != "dark" {
					t.Errorf("GetByUserID() ThemeMode = %v, want dark", preferences.ThemeMode)
				}
				if preferences.ThemeBackground == nil || *preferences.ThemeBackground != background {
					t.Errorf("GetByUserID() ThemeBackground = %v, want %v", preferences.ThemeBackground, background)
				}
				if preferences.ThemeAccentColor == nil || *preferences.ThemeAccentColor != accentColor {
					t.Errorf("GetByUserID() ThemeAccentColor = %v, want %v", preferences.ThemeAccentColor, accentColor)
				}
			}
		})
	}
}

func TestPreferencesRepository_Upsert(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	// Create second test user
	seedUser(t, db, "user-2")

	// Insert initial preferences for user-1
	_, err := db.Exec(`
		INSERT INTO user_preferences (id, user_id, theme_mode, theme_background, theme_accent_color, created_at, updated_at)
		VALUES ($1, $2, 'light', NULL, NULL, $3, $4)
	`, testutil.ID("pref-1"), testutil.ID("user-1"), time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to insert test preferences: %v", err)
	}

	accentColor1 := "#3B82F6"
	accentColor2 := "#10B981"

	tests := []struct {
		name    string
		userID  string
		req     *models.PreferencesUpdateRequest
		isNew   bool
		wantErr bool
	}{
		{
			name:   "Upsert for existing user (update)",
			userID: testutil.ID("user-1"),
			req: &models.PreferencesUpdateRequest{
				ThemeMode:        stringPtr("dark"),
				ThemeAccentColor: nullableString(accentColor1),
			},
			isNew:   false,
			wantErr: false,
		},
		{
			name:   "Upsert for new user (insert)",
			userID: testutil.ID("user-2"),
			req: &models.PreferencesUpdateRequest{
				ThemeMode:        stringPtr("light"),
				ThemeAccentColor: nullableString(accentColor2),
			},
			isNew:   true,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Upsert(ctx, tt.userID, tt.req)
			if (err != nil) != tt.wantErr {
				t.Errorf("Upsert() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				// Verify upsert was applied
				preferences, err := repo.GetByUserID(ctx, tt.userID)
				if err != nil {
					t.Fatalf("Failed to retrieve upserted preferences: %v", err)
				}
				if tt.req.ThemeMode != nil && preferences.ThemeMode != *tt.req.ThemeMode {
					t.Errorf("Upsert() ThemeMode = %v, want %v", preferences.ThemeMode, *tt.req.ThemeMode)
				}
				if tt.req.ThemeAccentColor.IsSet() && tt.req.ThemeAccentColor.GetValue() != nil {
					if preferences.ThemeAccentColor == nil || *preferences.ThemeAccentColor != *tt.req.ThemeAccentColor.GetValue() {
						t.Errorf("Upsert() ThemeAccentColor = %v, want %v", preferences.ThemeAccentColor, tt.req.ThemeAccentColor.GetValue())
					}
				}
			}
		})
	}

	// Verify user-1 was updated (not duplicated)
	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM user_preferences WHERE user_id = $1", testutil.ID("user-1")).Scan(&count)
	if err != nil {
		t.Fatalf("Failed to count preferences: %v", err)
	}
	if count != 1 {
		t.Errorf("Upsert created duplicate row, got %d rows for user-1, want 1", count)
	}
}

func TestPreferencesRepository_Upsert_MultipleUpdates(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	accentColor1 := "#3B82F6"
	accentColor2 := "#EF4444"
	accentColor3 := "#10B981"

	// First upsert (insert)
	req1 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("light"),
		ThemeAccentColor: nullableString(accentColor1),
	}
	err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
	if err != nil {
		t.Fatalf("First Upsert() failed: %v", err)
	}

	// Second upsert (update)
	req2 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("dark"),
		ThemeAccentColor: nullableString(accentColor2),
	}
	err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
	if err != nil {
		t.Fatalf("Second Upsert() failed: %v", err)
	}

	// Third upsert (update)
	req3 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("light"),
		ThemeAccentColor: nullableString(accentColor3),
	}
	err = repo.Upsert(ctx, testutil.ID("user-1"), req3)
	if err != nil {
		t.Fatalf("Third Upsert() failed: %v", err)
	}

	// Verify only one row exists
	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM user_preferences WHERE user_id = $1", testutil.ID("user-1")).Scan(&count)
	if err != nil {
		t.Fatalf("Failed to count preferences: %v", err)
	}
	if count != 1 {
		t.Errorf("Multiple Upserts created %d rows, want 1", count)
	}

	// Verify final state
	preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByUserID() failed: %v", err)
	}
	if preferences.ThemeMode != "light" {
		t.Errorf("Final ThemeMode = %v, want light", preferences.ThemeMode)
	}
	if preferences.ThemeAccentColor == nil || *preferences.ThemeAccentColor != accentColor3 {
		t.Errorf("Final ThemeAccentColor = %v, want %v", preferences.ThemeAccentColor, accentColor3)
	}
}

func TestPreferencesRepository_NullFields(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	// Upsert with omitted optional fields
	req := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("dark"),
		ThemeBackground:  nullableStringOmitted(),
		ThemeAccentColor: nullableStringOmitted(),
	}

	err := repo.Upsert(ctx, testutil.ID("user-1"), req)
	if err != nil {
		t.Fatalf("Upsert() failed: %v", err)
	}

	// Retrieve and verify nil fields
	preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByUserID() failed: %v", err)
	}

	if preferences.ThemeBackground != nil {
		t.Errorf("ThemeBackground = %v, want nil", preferences.ThemeBackground)
	}
	if preferences.ThemeAccentColor != nil {
		t.Errorf("ThemeAccentColor = %v, want nil", preferences.ThemeAccentColor)
	}
	if preferences.ThemeMode != "dark" {
		t.Errorf("ThemeMode = %v, want dark", preferences.ThemeMode)
	}
}

func TestPreferencesRepository_ExplicitNullVsOmitted(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	// Step 1: Create preferences with background and accent color
	initialBg := "https://example.com/bg.jpg"
	initialAccent := "#3B82F6"
	req1 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("light"),
		ThemeBackground:  nullableString(initialBg),
		ThemeAccentColor: nullableString(initialAccent),
	}
	err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
	if err != nil {
		t.Fatalf("Initial Upsert() failed: %v", err)
	}

	// Verify initial values
	prefs, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByUserID() failed: %v", err)
	}
	if prefs.ThemeBackground == nil || *prefs.ThemeBackground != initialBg {
		t.Errorf("Initial ThemeBackground = %v, want %v", prefs.ThemeBackground, initialBg)
	}
	if prefs.ThemeAccentColor == nil || *prefs.ThemeAccentColor != initialAccent {
		t.Errorf("Initial ThemeAccentColor = %v, want %v", prefs.ThemeAccentColor, initialAccent)
	}

	// Step 2: Update with OMITTED fields - should preserve existing values
	req2 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("dark"),
		ThemeBackground:  nullableStringOmitted(), // Field omitted
		ThemeAccentColor: nullableStringOmitted(), // Field omitted
	}
	err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
	if err != nil {
		t.Fatalf("Upsert with omitted fields failed: %v", err)
	}

	// Verify values are PRESERVED
	prefs, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByUserID() after omit failed: %v", err)
	}
	if prefs.ThemeBackground == nil || *prefs.ThemeBackground != initialBg {
		t.Errorf("After omit, ThemeBackground = %v, want %v (should be preserved)", prefs.ThemeBackground, initialBg)
	}
	if prefs.ThemeAccentColor == nil || *prefs.ThemeAccentColor != initialAccent {
		t.Errorf("After omit, ThemeAccentColor = %v, want %v (should be preserved)", prefs.ThemeAccentColor, initialAccent)
	}
	if prefs.ThemeMode != "dark" {
		t.Errorf("ThemeMode = %v, want dark", prefs.ThemeMode)
	}

	// Step 3: Update with EXPLICIT NULL - should clear the fields
	req3 := &models.PreferencesUpdateRequest{
		ThemeMode:        stringPtr("light"),
		ThemeBackground:  nullableStringNull(), // Explicit null
		ThemeAccentColor: nullableStringNull(), // Explicit null
	}
	err = repo.Upsert(ctx, testutil.ID("user-1"), req3)
	if err != nil {
		t.Fatalf("Upsert with explicit null failed: %v", err)
	}

	// Verify values are CLEARED
	prefs, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetByUserID() after null failed: %v", err)
	}
	if prefs.ThemeBackground != nil {
		t.Errorf("After explicit null, ThemeBackground = %v, want nil (should be cleared)", prefs.ThemeBackground)
	}
	if prefs.ThemeAccentColor != nil {
		t.Errorf("After explicit null, ThemeAccentColor = %v, want nil (should be cleared)", prefs.ThemeAccentColor)
	}
	if prefs.ThemeMode != "light" {
		t.Errorf("ThemeMode = %v, want light", prefs.ThemeMode)
	}
}

func TestPreferencesRepository_OpenInNewTab(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("default value is true", func(t *testing.T) {
		// Create preferences without specifying OpenInNewTab
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if !preferences.OpenInNewTab {
			t.Errorf("OpenInNewTab = %v, want true (default)", preferences.OpenInNewTab)
		}
	})

	t.Run("can set to false", func(t *testing.T) {
		openInNewTabFalse := false
		req := &models.PreferencesUpdateRequest{
			ThemeMode:    stringPtr("light"),
			OpenInNewTab: &openInNewTabFalse,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.OpenInNewTab {
			t.Errorf("OpenInNewTab = %v, want false", preferences.OpenInNewTab)
		}
	})

	t.Run("can set to true explicitly", func(t *testing.T) {
		openInNewTabTrue := true
		req := &models.PreferencesUpdateRequest{
			ThemeMode:    stringPtr("dark"),
			OpenInNewTab: &openInNewTabTrue,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if !preferences.OpenInNewTab {
			t.Errorf("OpenInNewTab = %v, want true", preferences.OpenInNewTab)
		}
	})

	t.Run("nil value defaults to true", func(t *testing.T) {
		// Set to false explicitly
		openInNewTabFalse := false
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode:    stringPtr("light"),
			OpenInNewTab: &openInNewTabFalse,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Verify it's false
		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after first upsert failed: %v", err)
		}
		if preferences.OpenInNewTab {
			t.Errorf("OpenInNewTab = %v, want false", preferences.OpenInNewTab)
		}

		// Update with nil OpenInNewTab (should preserve existing value - partial update)
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			// OpenInNewTab not set (nil), should preserve existing value (false)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after second upsert failed: %v", err)
		}

		// OpenInNewTab should still be false (preserved from first update)
		if preferences.OpenInNewTab {
			t.Errorf("OpenInNewTab = %v, want false (preserved from previous value)", preferences.OpenInNewTab)
		}
	})
}

func TestPreferencesRepository_EnableCardResizing(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("default value is true", func(t *testing.T) {
		// Create preferences without specifying EnableCardResizing
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if !preferences.EnableCardResizing {
			t.Errorf("EnableCardResizing = %v, want true (default)", preferences.EnableCardResizing)
		}
	})

	t.Run("can set to false", func(t *testing.T) {
		enableCardResizingFalse := false
		req := &models.PreferencesUpdateRequest{
			ThemeMode:          stringPtr("light"),
			EnableCardResizing: &enableCardResizingFalse,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.EnableCardResizing {
			t.Errorf("EnableCardResizing = %v, want false", preferences.EnableCardResizing)
		}
	})

	t.Run("can set to true explicitly", func(t *testing.T) {
		enableCardResizingTrue := true
		req := &models.PreferencesUpdateRequest{
			ThemeMode:          stringPtr("dark"),
			EnableCardResizing: &enableCardResizingTrue,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if !preferences.EnableCardResizing {
			t.Errorf("EnableCardResizing = %v, want true", preferences.EnableCardResizing)
		}
	})

	t.Run("nil value preserves existing", func(t *testing.T) {
		// Set to false explicitly
		enableCardResizingFalse := false
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode:          stringPtr("light"),
			EnableCardResizing: &enableCardResizingFalse,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Verify it's false
		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after first upsert failed: %v", err)
		}
		if preferences.EnableCardResizing {
			t.Errorf("EnableCardResizing = %v, want false", preferences.EnableCardResizing)
		}

		// Update with nil EnableCardResizing (should preserve existing value)
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			// EnableCardResizing not set (nil), should preserve existing value (false)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after second upsert failed: %v", err)
		}

		// EnableCardResizing should still be false (preserved from first update)
		if preferences.EnableCardResizing {
			t.Errorf("EnableCardResizing = %v, want false (preserved from previous value)", preferences.EnableCardResizing)
		}
	})
}

func TestPreferencesRepository_CardScale(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("default value is medium", func(t *testing.T) {
		// Create preferences without specifying CardScale
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "medium" {
			t.Errorf("CardScale = %v, want medium (default)", preferences.CardScale)
		}
	})

	t.Run("can set to small", func(t *testing.T) {
		cardScaleSmall := "small"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			CardScale: &cardScaleSmall,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "small" {
			t.Errorf("CardScale = %v, want small", preferences.CardScale)
		}
	})

	t.Run("can set to medium", func(t *testing.T) {
		cardScaleMedium := "medium"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			CardScale: &cardScaleMedium,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "medium" {
			t.Errorf("CardScale = %v, want medium", preferences.CardScale)
		}
	})

	t.Run("can set to large explicitly", func(t *testing.T) {
		cardScaleLarge := "large"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			CardScale: &cardScaleLarge,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "large" {
			t.Errorf("CardScale = %v, want large", preferences.CardScale)
		}
	})

	t.Run("nil value preserves existing", func(t *testing.T) {
		// Set to small explicitly
		cardScaleSmall := "small"
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			CardScale: &cardScaleSmall,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Verify it's small
		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after first upsert failed: %v", err)
		}
		if preferences.CardScale != "small" {
			t.Errorf("CardScale = %v, want small", preferences.CardScale)
		}

		// Update with nil CardScale (should preserve existing value)
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			// CardScale not set (nil), should preserve existing value (small)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after second upsert failed: %v", err)
		}

		// CardScale should still be small (preserved from first update)
		if preferences.CardScale != "small" {
			t.Errorf("CardScale = %v, want small (preserved from previous value)", preferences.CardScale)
		}
	})
}

func TestPreferencesRepository_CardScaleDefaultForNewUsers(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("new user without card_scale gets medium as default", func(t *testing.T) {
		// Create preferences without specifying CardScale (simulating new user)
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			// CardScale intentionally omitted
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		// Retrieve preferences
		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		// Verify default is medium
		if preferences.CardScale != "medium" {
			t.Errorf("New user CardScale = %v, want medium (default for new users)", preferences.CardScale)
		}
	})

	t.Run("database default column constraint is medium", func(t *testing.T) {
		// Insert user preferences directly using database defaults
		now := time.Now()
		userDirect := seedUser(t, db, "user-direct")
		result, err := db.Exec(`
			INSERT INTO user_preferences (user_id, theme_mode, created_at, updated_at)
			VALUES ($1, 'light', $2, $3)
		`, userDirect, now, now)
		if err != nil {
			t.Fatalf("Direct insert failed: %v", err)
		}

		rowsAffected, _ := result.RowsAffected()
		if rowsAffected != 1 {
			t.Fatalf("Expected 1 row inserted, got %d", rowsAffected)
		}

		// Verify the database default was applied
		var cardScale string
		err = db.QueryRow("SELECT card_scale FROM user_preferences WHERE user_id = $1", userDirect).Scan(&cardScale)
		if err != nil {
			t.Fatalf("Failed to retrieve card_scale: %v", err)
		}

		if cardScale != "medium" {
			t.Errorf("Database default card_scale = %v, want medium", cardScale)
		}
	})
}

func TestPreferencesRepository_ViewMode(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("default value is grid", func(t *testing.T) {
		// Create preferences without specifying ViewMode
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.ViewMode != "grid" {
			t.Errorf("ViewMode = %v, want grid (default)", preferences.ViewMode)
		}
	})

	t.Run("can set to list", func(t *testing.T) {
		viewModeList := "list"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			ViewMode:  &viewModeList,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list", preferences.ViewMode)
		}
	})

	t.Run("can set to grid explicitly", func(t *testing.T) {
		viewModeGrid := "grid"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			ViewMode:  &viewModeGrid,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.ViewMode != "grid" {
			t.Errorf("ViewMode = %v, want grid", preferences.ViewMode)
		}
	})

	t.Run("nil value preserves existing", func(t *testing.T) {
		// Set to list explicitly
		viewModeList := "list"
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			ViewMode:  &viewModeList,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Verify it's list
		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after first upsert failed: %v", err)
		}
		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list", preferences.ViewMode)
		}

		// Update with nil ViewMode (should preserve existing value)
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			// ViewMode not set (nil), should preserve existing value (list)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() after second upsert failed: %v", err)
		}

		// ViewMode should still be list (preserved from first update)
		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list (preserved from previous value)", preferences.ViewMode)
		}
	})
}

func TestPreferencesRepository_CardScaleAndViewMode_Combined(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()

	repo := NewPreferencesRepository(db)
	ctx := context.Background()

	t.Run("can set both card_scale and view_mode together", func(t *testing.T) {
		cardScale := "small"
		viewMode := "list"
		req := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			CardScale: &cardScale,
			ViewMode:  &viewMode,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req)
		if err != nil {
			t.Fatalf("Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "small" {
			t.Errorf("CardScale = %v, want small", preferences.CardScale)
		}
		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list", preferences.ViewMode)
		}
	})

	t.Run("card_scale preserved when only view_mode updated", func(t *testing.T) {
		// First, set both
		cardScale := "medium"
		viewMode := "grid"
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			CardScale: &cardScale,
			ViewMode:  &viewMode,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Then update only ViewMode
		viewModeList := "list"
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			ViewMode:  &viewModeList,
			// CardScale not set (nil)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "medium" {
			t.Errorf("CardScale = %v, want medium (should be preserved)", preferences.CardScale)
		}
		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list (should be updated)", preferences.ViewMode)
		}
	})

	t.Run("view_mode preserved when only card_scale updated", func(t *testing.T) {
		// First, set both
		cardScale := "large"
		viewMode := "list"
		req1 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("light"),
			CardScale: &cardScale,
			ViewMode:  &viewMode,
		}
		err := repo.Upsert(ctx, testutil.ID("user-1"), req1)
		if err != nil {
			t.Fatalf("First Upsert() failed: %v", err)
		}

		// Then update only CardScale
		cardScaleSmall := "small"
		req2 := &models.PreferencesUpdateRequest{
			ThemeMode: stringPtr("dark"),
			CardScale: &cardScaleSmall,
			// ViewMode not set (nil)
		}
		err = repo.Upsert(ctx, testutil.ID("user-1"), req2)
		if err != nil {
			t.Fatalf("Second Upsert() failed: %v", err)
		}

		preferences, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		if err != nil {
			t.Fatalf("GetByUserID() failed: %v", err)
		}

		if preferences.CardScale != "small" {
			t.Errorf("CardScale = %v, want small (should be updated)", preferences.CardScale)
		}
		if preferences.ViewMode != "list" {
			t.Errorf("ViewMode = %v, want list (should be preserved)", preferences.ViewMode)
		}
	})
}

func TestPreferencesRepository_WallpaperAndGlass(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()
	repo := NewPreferencesRepository(db)
	ctx := context.Background()
	intPtr := func(v int) *int { return &v }

	// A first save of one field gives the defaults for the rest: glass cards
	// since migration 000035
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{WallpaperDim: intPtr(40)}))
	prefs, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, []int{0, 40, 75, 12}, []int{prefs.WallpaperBlur, prefs.WallpaperDim, prefs.CardOpacity, prefs.CardBlur})
	assert.Equal(t, "medium", prefs.CardScale)
	assert.True(t, prefs.OpenInNewTab)

	// Later saves only touch what they send, and 0 is a value, not "omitted"
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{
		WallpaperBlur: intPtr(8), CardOpacity: intPtr(0), CardBlur: intPtr(12),
	}))
	prefs, err = repo.GetByUserID(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, []int{8, 40, 0, 12}, []int{prefs.WallpaperBlur, prefs.WallpaperDim, prefs.CardOpacity, prefs.CardBlur})

	resp := prefs.ToResponse()
	assert.Equal(t, 8, resp.WallpaperBlur)
	assert.Equal(t, 0, resp.CardOpacity)
}

func TestPreferencesRepository_StripIntegrations(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()
	repo := NewPreferencesRepository(db)
	ctx := context.Background()
	seedUser(t, db, "user-2")

	strip := func(enabled bool, chips ...models.StatusChip) *models.PreferencesUpdateRequest {
		return &models.PreferencesUpdateRequest{StatusStrip: &models.StatusStrip{Enabled: enabled, Chips: chips}}
	}
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), strip(true,
		models.StatusChip{Source: "integration", ID: "i-1", KPI: "queued"},
		models.StatusChip{Source: "widget", ID: "w-1", KPI: "CPU"},
	)))
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-2"), strip(false, models.StatusChip{Source: "integration", ID: "i-2", KPI: "x"})))

	used, err := repo.StripIntegrations(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"i-1": {testutil.ID("user-1")}}, used, "only enabled strips, only integrations")

	// Another strip showing i-1 keeps user-1 in the list
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-2"), strip(true, models.StatusChip{Source: "integration", ID: "i-1", KPI: "x"})))
	used, err = repo.StripIntegrations(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{testutil.ID("user-1"), testutil.ID("user-2")}, used["i-1"])
}

func TestPreferencesRepository_Language(t *testing.T) {
	db := setupPreferencesTestDB(t)
	defer db.Close()
	repo := NewPreferencesRepository(db)
	ctx := context.Background()
	language := func() *string {
		t.Helper()
		prefs, err := repo.GetByUserID(ctx, testutil.ID("user-1"))
		require.NoError(t, err)
		return prefs.Language
	}

	// A new row follows the browser
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{ThemeMode: stringPtr("dark")}))
	assert.Nil(t, language())

	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{Language: nullableString("nl")}))
	assert.Equal(t, stringPtr("nl"), language())

	// Omitted keeps it, null clears it
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{ThemeMode: stringPtr("light")}))
	assert.Equal(t, stringPtr("nl"), language())
	require.NoError(t, repo.Upsert(ctx, testutil.ID("user-1"), &models.PreferencesUpdateRequest{Language: nullableStringNull()}))
	assert.Nil(t, language())
}
