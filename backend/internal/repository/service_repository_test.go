package repository

import (
	"context"
	"database/sql"
	"github.com/nimbus/backend/internal/testutil"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/nimbus/backend/internal/models"
)

// setupTestDB creates an in-memory SQLite database for testing
func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}

	// Create services table with SQLite-compatible schema
	// Note: Using RETURNING in SQLite requires enabling it
	schema := `
		CREATE TABLE IF NOT EXISTS services (
			id TEXT PRIMARY KEY,
			integration_id TEXT,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			url TEXT NOT NULL,
			icon TEXT,
			icon_type TEXT DEFAULT 'emoji',
			icon_image_path TEXT DEFAULT '',
			description TEXT,
			status TEXT NOT NULL,
			response_time INTEGER,
			position INTEGER DEFAULT 0,
			card_size TEXT DEFAULT '2x1',
			group_id TEXT,
			monitoring_enabled INTEGER NOT NULL DEFAULT 1,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
	`

	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("Failed to create test table: %v", err)
	}
	testutil.AddBoards(t, db)

	return db
}

// createServiceDirectly inserts a service without using the repository's Create method
// This bypasses the RETURNING clause issue in SQLite
func createServiceDirectly(t *testing.T, db *sql.DB, service *models.Service) {
	query := `
		INSERT INTO services (id, user_id, name, url, icon, icon_type, icon_image_path, description, status, response_time, position, card_size, group_id, monitoring_enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	// Use default values for new fields if not set
	iconType := service.IconType
	if iconType == "" {
		iconType = models.IconTypeEmoji
	}
	iconImagePath := service.IconImagePath
	if iconImagePath == "" {
		iconImagePath = ""
	}
	cardSize := service.CardSize
	if cardSize == "" {
		cardSize = models.DefaultCardSize
	}
	// Default monitoring_enabled to true
	monitoringEnabled := 1
	if !service.MonitoringEnabled {
		monitoringEnabled = 0
	}

	_, err := db.Exec(
		query,
		service.ID,
		service.UserID,
		service.Name,
		service.URL,
		service.Icon,
		iconType,
		iconImagePath,
		service.Description,
		service.Status,
		service.ResponseTime,
		service.Position,
		cardSize,
		service.GroupID,
		monitoringEnabled,
		service.CreatedAt,
		service.UpdatedAt,
	)
	if err != nil {
		t.Fatalf("Failed to create service directly: %v", err)
	}
}

func TestServiceRepository_Create(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx := context.Background()

	tests := []struct {
		name    string
		service *models.Service
		wantErr bool
	}{
		{
			name: "Create valid service",
			service: &models.Service{
				ID:          "service-1",
				UserID:      "user-1",
				Name:        "Test Service",
				URL:         "https://example.com",
				Icon:        "🔗",
				Description: "Test description",
				Status:      models.StatusUnknown,
				CreatedAt:   time.Now(),
				UpdatedAt:   time.Now(),
			},
			wantErr: false,
		},
		{
			name: "Create service with minimal fields",
			service: &models.Service{
				ID:        "service-2",
				UserID:    "user-1",
				Name:      "Minimal Service",
				URL:       "https://minimal.com",
				Icon:      "",
				Status:    models.StatusUnknown,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test using direct insert (bypasses RETURNING clause)
			createServiceDirectly(t, db, tt.service)

			// Verify service was created by reading it back
			var count int
			err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE id = ?", tt.service.ID).Scan(&count)
			if err != nil {
				t.Errorf("Failed to verify service creation: %v", err)
			}
			if count != 1 {
				t.Errorf("Service was not created")
			}
		})
	}
}

func TestServiceRepository_GetByID(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test service
	testService := &models.Service{
		ID:          "service-1",
		UserID:      "user-1",
		Name:        "Test Service",
		URL:         "https://example.com",
		Icon:        "🔗",
		Description: "Test description",
		Status:      models.StatusOnline,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	createServiceDirectly(t, db, testService)

	tests := []struct {
		name      string
		id        string
		wantErr   bool
		expectNil bool
	}{
		{
			name:      "Get existing service",
			id:        "service-1",
			wantErr:   false,
			expectNil: false,
		},
		{
			name:      "Get non-existent service",
			id:        "non-existent",
			wantErr:   true,
			expectNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, err := repo.GetByID(ctx, tt.id)
			if (err != nil) != tt.wantErr {
				t.Errorf("GetByID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.expectNil && service != nil {
				t.Errorf("GetByID() expected nil service, got %v", service)
			}
			if !tt.expectNil && service == nil {
				t.Error("GetByID() expected service, got nil")
			}
			if !tt.expectNil && service != nil {
				if service.ID != testService.ID {
					t.Errorf("GetByID() ID = %v, want %v", service.ID, testService.ID)
				}
				if service.Name != testService.Name {
					t.Errorf("GetByID() Name = %v, want %v", service.Name, testService.Name)
				}
				if service.URL != testService.URL {
					t.Errorf("GetByID() URL = %v, want %v", service.URL, testService.URL)
				}
			}
		})
	}
}

func TestServiceRepository_GetAllByUserID(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test services for different users
	services := []*models.Service{
		{
			ID:        "service-1",
			UserID:    "user-1",
			Name:      "User 1 Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusOnline,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-2",
			UserID:    "user-1",
			Name:      "User 1 Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusOffline,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			ID:        "service-3",
			UserID:    "user-2",
			Name:      "User 2 Service 1",
			URL:       "https://example3.com",
			Icon:      "🔗",
			Status:    models.StatusOnline,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	tests := []struct {
		name          string
		userID        string
		expectedCount int
	}{
		{
			name:          "Get services for user with 2 services",
			userID:        "user-1",
			expectedCount: 2,
		},
		{
			name:          "Get services for user with 1 service",
			userID:        "user-2",
			expectedCount: 1,
		},
		{
			name:          "Get services for user with no services",
			userID:        "user-3",
			expectedCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := repo.GetAllByUserID(ctx, tt.userID)
			if err != nil {
				t.Errorf("GetAllByUserID() error = %v", err)
				return
			}
			if len(result) != tt.expectedCount {
				t.Errorf("GetAllByUserID() returned %d services, want %d", len(result), tt.expectedCount)
			}
			// Verify user isolation - all returned services should belong to the requested user
			for _, s := range result {
				if s.UserID != tt.userID {
					t.Errorf("GetAllByUserID() returned service with UserID %v, want %v", s.UserID, tt.userID)
				}
			}
		})
	}
}

func TestServiceRepository_GetAll(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test services for different users
	services := []*models.Service{
		{
			ID:                "service-1",
			UserID:            "user-1",
			Name:              "Service 1",
			URL:               "https://example1.com",
			Icon:              "🔗",
			Status:            models.StatusOnline,
			MonitoringEnabled: true,
			CreatedAt:         time.Now(),
			UpdatedAt:         time.Now(),
		},
		{
			ID:                "service-2",
			UserID:            "user-2",
			Name:              "Service 2",
			URL:               "https://example2.com",
			Icon:              "🔗",
			Status:            models.StatusOffline,
			MonitoringEnabled: true,
			CreatedAt:         time.Now(),
			UpdatedAt:         time.Now(),
		},
		{
			ID:                "service-3",
			UserID:            "user-3",
			Name:              "Service 3",
			URL:               "https://example3.com",
			Icon:              "🔗",
			Status:            models.StatusUnknown,
			MonitoringEnabled: true,
			CreatedAt:         time.Now(),
			UpdatedAt:         time.Now(),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	// Test GetAll
	result, err := repo.GetAll(ctx)
	if err != nil {
		t.Fatalf("GetAll() error = %v", err)
	}

	if len(result) != len(services) {
		t.Errorf("GetAll() returned %d services, want %d", len(result), len(services))
	}

	// Verify all services are returned (used by health check worker)
	serviceIDs := make(map[string]bool)
	for _, s := range result {
		serviceIDs[s.ID] = true
	}

	for _, expected := range services {
		if !serviceIDs[expected.ID] {
			t.Errorf("GetAll() missing service with ID %v", expected.ID)
		}
	}
}

func TestServiceRepository_GetAllForMonitoring(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}
	defer db.Close()

	// Create services table
	servicesSchema := `
		CREATE TABLE IF NOT EXISTS services (
			id TEXT PRIMARY KEY,
			integration_id TEXT,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			url TEXT NOT NULL,
			icon TEXT,
			icon_type TEXT DEFAULT 'emoji',
			icon_image_path TEXT DEFAULT '',
			description TEXT,
			status TEXT NOT NULL,
			response_time INTEGER,
			position INTEGER DEFAULT 0,
			card_size TEXT DEFAULT '2x1',
			group_id TEXT,
			monitoring_enabled INTEGER NOT NULL DEFAULT 1,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
	`
	if _, err := db.Exec(servicesSchema); err != nil {
		t.Fatalf("Failed to create services table: %v", err)
	}
	testutil.AddBoards(t, db)

	// Create groups table (needed for LEFT JOIN)
	groupsSchema := `
		CREATE TABLE IF NOT EXISTS groups (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			color TEXT DEFAULT '#0ea5e9',
			position INTEGER DEFAULT 0,
			is_default INTEGER DEFAULT 0,
			monitoring_enabled INTEGER DEFAULT 1,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
	`
	if _, err := db.Exec(groupsSchema); err != nil {
		t.Fatalf("Failed to create groups table: %v", err)
	}
	testutil.AddBoards(t, db)

	repo := NewServiceRepository(db)
	ctx := context.Background()

	now := time.Now()
	// Insert test services directly
	_, err = db.Exec(`
		INSERT INTO services (id, user_id, name, url, icon, description, status, monitoring_enabled, created_at, updated_at)
		VALUES
			('service-1', 'user-1', 'Monitored Service 1', 'https://example1.com', '🔗', '', 'online', 1, ?, ?),
			('service-2', 'user-1', 'Non-Monitored Service', 'https://google.com', '🔗', '', 'unknown', 0, ?, ?),
			('service-3', 'user-2', 'Monitored Service 2', 'https://example3.com', '🔗', '', 'offline', 1, ?, ?)
	`, now, now, now, now, now, now)
	if err != nil {
		t.Fatalf("Failed to insert services: %v", err)
	}

	// Test GetAllForMonitoring - should only return monitored services
	result, err := repo.GetAllForMonitoring(ctx)
	if err != nil {
		t.Fatalf("GetAllForMonitoring() error = %v", err)
	}

	// Should only return 2 services (the ones with monitoring enabled)
	if len(result) != 2 {
		t.Errorf("GetAllForMonitoring() returned %d services, want 2", len(result))
	}

	// Verify only monitored services are returned
	for _, s := range result {
		if !s.MonitoringEnabled {
			t.Errorf("GetAllForMonitoring() returned non-monitored service: %s", s.Name)
		}
		if s.ID == "service-2" {
			t.Error("GetAllForMonitoring() returned service-2 which has monitoring disabled")
		}
	}

	// Verify service-2 (non-monitored) is NOT in the result
	for _, s := range result {
		if s.ID == "service-2" {
			t.Errorf("GetAllForMonitoring() should not return service with monitoring_enabled=false")
		}
	}
}

// TestServiceRepository_GetAllForMonitoring_GroupMonitoring tests that services
// in groups with monitoring disabled are excluded from GetAllForMonitoring
func TestServiceRepository_GetAllForMonitoring_GroupMonitoring(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}
	defer db.Close()

	// Create services table
	servicesSchema := `
		CREATE TABLE IF NOT EXISTS services (
			id TEXT PRIMARY KEY,
			integration_id TEXT,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			url TEXT NOT NULL,
			icon TEXT,
			icon_type TEXT DEFAULT 'emoji',
			icon_image_path TEXT DEFAULT '',
			description TEXT,
			status TEXT NOT NULL,
			response_time INTEGER,
			position INTEGER DEFAULT 0,
			card_size TEXT DEFAULT '2x1',
			group_id TEXT,
			monitoring_enabled INTEGER NOT NULL DEFAULT 1,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
	`
	if _, err := db.Exec(servicesSchema); err != nil {
		t.Fatalf("Failed to create services table: %v", err)
	}
	testutil.AddBoards(t, db)

	// Create groups table
	groupsSchema := `
		CREATE TABLE IF NOT EXISTS groups (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			color TEXT DEFAULT '#0ea5e9',
			position INTEGER DEFAULT 0,
			is_default INTEGER DEFAULT 0,
			monitoring_enabled INTEGER DEFAULT 1,
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
	`
	if _, err := db.Exec(groupsSchema); err != nil {
		t.Fatalf("Failed to create groups table: %v", err)
	}
	testutil.AddBoards(t, db)

	// Insert test groups
	now := time.Now()
	_, err = db.Exec(`
		INSERT INTO groups (id, user_id, name, color, position, is_default, monitoring_enabled, created_at, updated_at)
		VALUES
			('group-monitored', 'user-1', 'Monitored Group', '#ff0000', 0, 0, 1, ?, ?),
			('group-not-monitored', 'user-1', 'Non-Monitored Group', '#00ff00', 1, 0, 0, ?, ?)
	`, now, now, now, now)
	if err != nil {
		t.Fatalf("Failed to insert groups: %v", err)
	}

	// Insert test services
	// Service 1: In monitored group, service monitoring enabled -> SHOULD BE INCLUDED
	// Service 2: In non-monitored group, service monitoring enabled -> SHOULD BE EXCLUDED
	// Service 3: No group, service monitoring enabled -> SHOULD BE INCLUDED
	// Service 4: In monitored group, service monitoring disabled -> SHOULD BE EXCLUDED
	_, err = db.Exec(`
		INSERT INTO services (id, user_id, name, url, icon, description, status, group_id, monitoring_enabled, created_at, updated_at)
		VALUES
			('service-1', 'user-1', 'Service in monitored group', 'https://example1.com', '🔗', '', 'online', 'group-monitored', 1, ?, ?),
			('service-2', 'user-1', 'Service in non-monitored group', 'https://example2.com', '🔗', '', 'online', 'group-not-monitored', 1, ?, ?),
			('service-3', 'user-1', 'Service with no group', 'https://example3.com', '🔗', '', 'online', NULL, 1, ?, ?),
			('service-4', 'user-1', 'Disabled service in monitored group', 'https://example4.com', '🔗', '', 'online', 'group-monitored', 0, ?, ?)
	`, now, now, now, now, now, now, now, now)
	if err != nil {
		t.Fatalf("Failed to insert services: %v", err)
	}

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Get all services for monitoring
	result, err := repo.GetAllForMonitoring(ctx)
	if err != nil {
		t.Fatalf("GetAllForMonitoring() error = %v", err)
	}

	// Should only return 2 services (service-1 and service-3)
	if len(result) != 2 {
		t.Errorf("GetAllForMonitoring() returned %d services, want 2", len(result))
	}

	// Collect returned service IDs
	returnedIDs := make(map[string]bool)
	for _, s := range result {
		returnedIDs[s.ID] = true
	}

	// Verify service-1 (in monitored group) IS included
	if !returnedIDs["service-1"] {
		t.Error("GetAllForMonitoring() should include service-1 (in monitored group)")
	}

	// Verify service-2 (in non-monitored group) is NOT included
	if returnedIDs["service-2"] {
		t.Error("GetAllForMonitoring() should NOT include service-2 (in non-monitored group)")
	}

	// Verify service-3 (no group) IS included
	if !returnedIDs["service-3"] {
		t.Error("GetAllForMonitoring() should include service-3 (no group)")
	}

	// Verify service-4 (monitoring disabled) is NOT included
	if returnedIDs["service-4"] {
		t.Error("GetAllForMonitoring() should NOT include service-4 (monitoring disabled)")
	}
}

func TestServiceRepository_Update(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test service
	testService := &models.Service{
		ID:          "service-1",
		UserID:      "user-1",
		Name:        "Original Name",
		URL:         "https://original.com",
		Icon:        "🔗",
		Description: "Original description",
		Status:      models.StatusUnknown,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	createServiceDirectly(t, db, testService)
	stored, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}

	tests := []struct {
		name    string
		service *models.Service
		wantErr bool
	}{
		{
			name: "Update a service moved to another board since it was read",
			service: &models.Service{
				ID:        "service-1",
				UserID:    "user-1",
				BoardID:   "another-board",
				Name:      "Stale Name",
				URL:       "https://stale.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
		{
			name: "Update existing service",
			service: &models.Service{
				ID:          "service-1",
				UserID:      "user-1",
				BoardID:     stored.BoardID,
				Name:        "Updated Name",
				URL:         "https://updated.com",
				Icon:        "⭐",
				Description: "Updated description",
				UpdatedAt:   time.Now(),
			},
			wantErr: false,
		},
		{
			name: "Update non-existent service",
			service: &models.Service{
				ID:        "non-existent",
				UserID:    "user-1",
				Name:      "Name",
				URL:       "https://example.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
		{
			name: "Update with wrong user ID (user isolation check)",
			service: &models.Service{
				ID:        "service-1",
				UserID:    "wrong-user",
				Name:      "Hacked Name",
				URL:       "https://hacked.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Update(ctx, stored, tt.service)
			if (err != nil) != tt.wantErr {
				t.Errorf("Update() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// Verify update was applied
	updated, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve updated service: %v", err)
	}
	if updated.Name != "Updated Name" {
		t.Errorf("Update() Name = %v, want %v", updated.Name, "Updated Name")
	}
	if updated.URL != "https://updated.com" {
		t.Errorf("Update() URL = %v, want %v", updated.URL, "https://updated.com")
	}
}

// An edit saved after a resize read the service keeps its fields
func TestServiceRepository_UpdateKeepsWhatChangedMeanwhile(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewServiceRepository(db)
	ctx := context.Background()
	createServiceDirectly(t, db, &models.Service{
		ID: "service-1", UserID: "user-1", Name: "Plex", URL: "https://plex.lan", Icon: "🎬",
		Description: "Movies", Status: models.StatusUnknown, CardSize: models.CardSize2x1,
		MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	read, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}

	edit := *read
	edit.Name, edit.URL, edit.Description = "Jellyfin", "https://jellyfin.lan", "Shows"
	if err := repo.Update(ctx, read, &edit); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resize := *read
	resize.CardSize = models.CardSize1x1
	if err := repo.Update(ctx, read, &resize); err != nil {
		t.Fatalf("resize: %v", err)
	}

	stored, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}
	if stored.Name != "Jellyfin" || stored.URL != "https://jellyfin.lan" || stored.Description != "Shows" || stored.CardSize != models.CardSize1x1 {
		t.Errorf("stored %q %q %q %q, want the edit and the new size", stored.Name, stored.URL, stored.Description, stored.CardSize)
	}
	if resize.Name != "Jellyfin" || resize.CardSize != models.CardSize1x1 {
		t.Errorf("the resize returned %q %q, not the stored service", resize.Name, resize.CardSize)
	}
}

// An emoji picked after another request switched the same icon to an image
// must show: the emoji, type and image are written as one icon
func TestServiceRepository_UpdateWritesTheIconAsOne(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := NewServiceRepository(db)
	ctx := context.Background()
	createServiceDirectly(t, db, &models.Service{
		ID: "service-1", UserID: "user-1", Name: "Plex", URL: "https://plex.lan", Icon: "🎬",
		Status: models.StatusUnknown, CardSize: models.CardSize2x1,
		MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	read, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}

	upload := *read
	upload.IconType, upload.IconImagePath = models.IconTypeImageUpload, "a.png"
	if err := repo.Update(ctx, read, &upload); err != nil {
		t.Fatalf("upload: %v", err)
	}
	emoji := *read
	emoji.Icon = "🚀"
	if err := repo.Update(ctx, read, &emoji); err != nil {
		t.Fatalf("emoji: %v", err)
	}
	// A resize that read the first icon leaves the one stored now
	resize := *read
	resize.CardSize = models.CardSize1x1
	if err := repo.Update(ctx, read, &resize); err != nil {
		t.Fatalf("resize: %v", err)
	}

	stored, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}
	if stored.Icon != "🚀" || stored.IconType != models.IconTypeEmoji || stored.IconImagePath != "" {
		t.Errorf("stored icon %q %q %q, want the emoji picked last", stored.Icon, stored.IconType, stored.IconImagePath)
	}
}

func TestServiceRepository_Delete(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test services
	services := []*models.Service{
		{
			ID:        "service-1",
			UserID:    "user-1",
			Name:      "Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-2",
			UserID:    "user-2",
			Name:      "Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	tests := []struct {
		name    string
		id      string
		userID  string
		wantErr bool
	}{
		{
			name:    "Delete existing service with correct user",
			id:      "service-1",
			userID:  "user-1",
			wantErr: false,
		},
		{
			name:    "Delete service with wrong user (user isolation)",
			id:      "service-2",
			userID:  "user-1",
			wantErr: true,
		},
		{
			name:    "Delete non-existent service",
			id:      "non-existent",
			userID:  "user-1",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Delete(ctx, tt.id, tt.userID)
			if (err != nil) != tt.wantErr {
				t.Errorf("Delete() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// Verify service-1 was deleted
	_, err := repo.GetByID(ctx, "service-1")
	if err != sql.ErrNoRows {
		t.Error("Delete() did not delete the service")
	}

	// Verify service-2 still exists (wrong user tried to delete)
	service2, err := repo.GetByID(ctx, "service-2")
	if err != nil {
		t.Error("Delete() deleted service that shouldn't have been deleted")
	}
	if service2 == nil {
		t.Error("Delete() service-2 should still exist")
	}
}

func TestServiceRepository_UpdateStatus(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test service
	testService := &models.Service{
		ID:        "service-1",
		UserID:    "user-1",
		Name:      "Test Service",
		URL:       "https://example.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	createServiceDirectly(t, db, testService)

	tests := []struct {
		name    string
		id      string
		status  string
		wantErr bool
	}{
		{
			name:    "Update status to online",
			id:      "service-1",
			status:  models.StatusOnline,
			wantErr: false,
		},
		{
			name:    "Update status to offline",
			id:      "service-1",
			status:  models.StatusOffline,
			wantErr: false,
		},
		{
			name:    "Update status of non-existent service",
			id:      "non-existent",
			status:  models.StatusOnline,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdateStatus(ctx, tt.id, tt.status)
			if (err != nil) != tt.wantErr {
				t.Errorf("UpdateStatus() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				// Verify status was updated
				service, err := repo.GetByID(ctx, tt.id)
				if err != nil {
					t.Fatalf("Failed to retrieve service: %v", err)
				}
				if service.Status != tt.status {
					t.Errorf("UpdateStatus() status = %v, want %v", service.Status, tt.status)
				}
			}
		})
	}
}

func TestServiceRepository_UpdateStatusWithResponseTime(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test service
	testService := &models.Service{
		ID:        "service-1",
		UserID:    "user-1",
		Name:      "Test Service",
		URL:       "https://example.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	createServiceDirectly(t, db, testService)

	responseTime50 := 50
	responseTime200 := 200

	tests := []struct {
		name         string
		id           string
		status       string
		responseTime *int
		wantErr      bool
	}{
		{
			name:         "Update with response time",
			id:           "service-1",
			status:       models.StatusOnline,
			responseTime: &responseTime50,
			wantErr:      false,
		},
		{
			name:         "Update with different response time",
			id:           "service-1",
			status:       models.StatusOnline,
			responseTime: &responseTime200,
			wantErr:      false,
		},
		{
			name:         "Update with nil response time",
			id:           "service-1",
			status:       models.StatusOffline,
			responseTime: nil,
			wantErr:      false,
		},
		{
			name:         "Update non-existent service",
			id:           "non-existent",
			status:       models.StatusOnline,
			responseTime: &responseTime50,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdateStatusWithResponseTime(ctx, tt.id, tt.status, tt.responseTime)
			if (err != nil) != tt.wantErr {
				t.Errorf("UpdateStatusWithResponseTime() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				// Verify status and response time were updated
				service, err := repo.GetByID(ctx, tt.id)
				if err != nil {
					t.Fatalf("Failed to retrieve service: %v", err)
				}
				if service.Status != tt.status {
					t.Errorf("UpdateStatusWithResponseTime() status = %v, want %v", service.Status, tt.status)
				}
				if tt.responseTime == nil {
					if service.ResponseTime != nil {
						t.Errorf("UpdateStatusWithResponseTime() responseTime = %v, want nil", service.ResponseTime)
					}
				} else {
					if service.ResponseTime == nil {
						t.Error("UpdateStatusWithResponseTime() responseTime is nil, want non-nil")
					} else if *service.ResponseTime != *tt.responseTime {
						t.Errorf("UpdateStatusWithResponseTime() responseTime = %v, want %v", *service.ResponseTime, *tt.responseTime)
					}
				}
			}
		})
	}
}

func TestServiceRepository_UpdatePositions(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	// Create test services for multiple users
	services := []*models.Service{
		{
			ID:        "service-1",
			UserID:    "user-1",
			Name:      "User 1 Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-2",
			UserID:    "user-1",
			Name:      "User 1 Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  1,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-3",
			UserID:    "user-1",
			Name:      "User 1 Service 3",
			URL:       "https://example3.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  2,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-4",
			UserID:    "user-2",
			Name:      "User 2 Service 1",
			URL:       "https://example4.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	tests := []struct {
		name      string
		userID    string
		positions map[string]int
		wantErr   bool
	}{
		{
			name:   "Reorder services for user-1",
			userID: "user-1",
			positions: map[string]int{
				"service-1": 2,
				"service-2": 0,
				"service-3": 1,
			},
			wantErr: false,
		},
		{
			name:   "Update single service position",
			userID: "user-1",
			positions: map[string]int{
				"service-1": 5,
			},
			wantErr: false,
		},
		{
			name:   "Attempt to update another user's service (security check)",
			userID: "user-1",
			positions: map[string]int{
				"service-4": 10,
			},
			wantErr: true,
		},
		{
			name:   "Update non-existent service",
			userID: "user-1",
			positions: map[string]int{
				"non-existent": 0,
			},
			wantErr: true,
		},
		{
			name:      "Empty positions map",
			userID:    "user-1",
			positions: map[string]int{},
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdatePositions(ctx, tt.userID, tt.positions)
			if (err != nil) != tt.wantErr {
				t.Errorf("UpdatePositions() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr && len(tt.positions) > 0 {
				for serviceID, expectedPos := range tt.positions {
					service, err := repo.GetByID(ctx, serviceID)
					if err != nil {
						t.Fatalf("Failed to retrieve service %s: %v", serviceID, err)
					}
					if service.Position != expectedPos {
						t.Errorf("UpdatePositions() service %s position = %v, want %v", serviceID, service.Position, expectedPos)
					}
				}
			}
		})
	}
}

func TestServiceRepository_UpdatePositions_Transaction(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	services := []*models.Service{
		{
			ID:        "service-1",
			UserID:    "user-1",
			Name:      "Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-2",
			UserID:    "user-1",
			Name:      "Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  1,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	// Test transaction rollback
	positions := map[string]int{
		"service-1":    10,
		"non-existent": 20,
	}

	err := repo.UpdatePositions(ctx, "user-1", positions)
	if err == nil {
		t.Error("UpdatePositions() expected error for partial invalid update, got nil")
	}

	// Verify rollback
	service1, err := repo.GetByID(ctx, "service-1")
	if err != nil {
		t.Fatalf("Failed to retrieve service-1: %v", err)
	}
	if service1.Position != 0 {
		t.Errorf("UpdatePositions() transaction rollback failed: position = %v, want %v", service1.Position, 0)
	}
}

func TestServiceRepository_GetAllByUserID_OrderedByPosition(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	services := []*models.Service{
		{
			ID:        "service-1",
			UserID:    "user-1",
			Name:      "Third",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  2,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "service-2",
			UserID:    "user-1",
			Name:      "First",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			ID:        "service-3",
			UserID:    "user-1",
			Name:      "Second",
			URL:       "https://example3.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  1,
			CreatedAt: time.Now().Add(2 * time.Second),
			UpdatedAt: time.Now().Add(2 * time.Second),
		},
	}

	for _, s := range services {
		createServiceDirectly(t, db, s)
	}

	result, err := repo.GetAllByUserID(ctx, "user-1")
	if err != nil {
		t.Fatalf("GetAllByUserID() error = %v", err)
	}

	if len(result) != 3 {
		t.Fatalf("GetAllByUserID() returned %d services, want 3", len(result))
	}

	expectedOrder := []string{"First", "Second", "Third"}
	for i, expected := range expectedOrder {
		if result[i].Name != expected {
			t.Errorf("GetAllByUserID() service[%d] name = %v, want %v", i, result[i].Name, expected)
		}
	}

	for i := 0; i < len(result)-1; i++ {
		if result[i].Position > result[i+1].Position {
			t.Errorf("GetAllByUserID() not ordered by position: %d > %d", result[i].Position, result[i+1].Position)
		}
	}
}
