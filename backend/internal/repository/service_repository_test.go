package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
)

// createServiceDirectly inserts a service as given, for a test that needs
// its ID or position: Create picks both. An empty BoardID is the user's
// default board.
func createServiceDirectly(t *testing.T, db *sql.DB, service *models.Service) {
	t.Helper()
	query := `
		INSERT INTO services (id, user_id, name, url, icon, icon_type, icon_image_path, description, status, response_time, position, card_size, group_id, monitoring_enabled, created_at, updated_at, board_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
	`
	// Use default values for new fields if not set
	iconType := service.IconType
	if iconType == "" {
		iconType = models.IconTypeEmoji
	}
	cardSize := service.CardSize
	if cardSize == "" {
		cardSize = models.DefaultCardSize
	}
	if service.BoardID == "" {
		service.BoardID = defaultBoardOf(t, db, service.UserID)
	}

	_, err := db.Exec(
		query,
		service.ID,
		service.UserID,
		service.Name,
		service.URL,
		service.Icon,
		iconType,
		service.IconImagePath,
		service.Description,
		service.Status,
		service.ResponseTime,
		service.Position,
		cardSize,
		service.GroupID,
		service.MonitoringEnabled,
		service.CreatedAt,
		service.UpdatedAt,
		service.BoardID,
	)
	if err != nil {
		t.Fatalf("Failed to create service directly: %v", err)
	}
}

func TestServiceRepository_Create(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	tests := []struct {
		name    string
		service *models.Service
		wantErr bool
	}{
		{
			name: "Create valid service",
			service: &models.Service{
				UserID:      testutil.ID("user-1"),
				Name:        "Test Service",
				URL:         "https://example.com",
				Icon:        "🔗",
				Description: "Test description",
				Status:      models.StatusUnknown,
				IconType:    models.IconTypeEmoji,
				CardSize:    models.CardSize2x1,
				CreatedAt:   time.Now(),
				UpdatedAt:   time.Now(),
			},
			wantErr: false,
		},
		{
			name: "Create service with minimal fields",
			service: &models.Service{
				UserID:    testutil.ID("user-1"),
				Name:      "Minimal Service",
				URL:       "https://minimal.com",
				Icon:      "",
				Status:    models.StatusUnknown,
				IconType:  models.IconTypeEmoji,
				CardSize:  models.CardSize2x1,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := repo.Create(ctx, tt.service); (err != nil) != tt.wantErr {
				t.Fatalf("Create() error = %v, wantErr %v", err, tt.wantErr)
			}

			// Verify service was created by reading it back
			var count int
			err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM services WHERE id = $1", tt.service.ID).Scan(&count)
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
		ID:          testutil.ID("service-1"),
		UserID:      testutil.ID("user-1"),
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
			id:        testutil.ID("service-1"),
			wantErr:   false,
			expectNil: false,
		},
		{
			name:      "Get non-existent service",
			id:        testutil.ID("non-existent"),
			wantErr:   true,
			expectNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, err := repo.GetByID(ctx, tt.id)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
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
			ID:        testutil.ID("service-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusOnline,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-2"),
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusOffline,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			ID:        testutil.ID("service-3"),
			UserID:    testutil.ID("user-2"),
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
			userID:        testutil.ID("user-1"),
			expectedCount: 2,
		},
		{
			name:          "Get services for user with 1 service",
			userID:        testutil.ID("user-2"),
			expectedCount: 1,
		},
		{
			name:          "Get services for user with no services",
			userID:        testutil.ID("user-3"),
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
	seedUser(t, db, "user-3")

	// Create test services for different users
	services := []*models.Service{
		{
			ID:                testutil.ID("service-1"),
			UserID:            testutil.ID("user-1"),
			Name:              "Service 1",
			URL:               "https://example1.com",
			Icon:              "🔗",
			Status:            models.StatusOnline,
			MonitoringEnabled: true,
			CreatedAt:         time.Now(),
			UpdatedAt:         time.Now(),
		},
		{
			ID:                testutil.ID("service-2"),
			UserID:            testutil.ID("user-2"),
			Name:              "Service 2",
			URL:               "https://example2.com",
			Icon:              "🔗",
			Status:            models.StatusOffline,
			MonitoringEnabled: true,
			CreatedAt:         time.Now(),
			UpdatedAt:         time.Now(),
		},
		{
			ID:                testutil.ID("service-3"),
			UserID:            testutil.ID("user-3"),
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
	db := setupTestDB(t)
	defer db.Close()

	repo := NewServiceRepository(db)
	ctx := context.Background()

	now := time.Now()
	// Insert test services directly
	for _, s := range []*models.Service{
		{ID: testutil.ID("service-1"), UserID: testutil.ID("user-1"), Name: "Monitored Service 1", URL: "https://example1.com", Icon: "🔗", Status: "online", MonitoringEnabled: true},
		{ID: testutil.ID("service-2"), UserID: testutil.ID("user-1"), Name: "Non-Monitored Service", URL: "https://google.com", Icon: "🔗", Status: "unknown", MonitoringEnabled: false},
		{ID: testutil.ID("service-3"), UserID: testutil.ID("user-2"), Name: "Monitored Service 2", URL: "https://example3.com", Icon: "🔗", Status: "offline", MonitoringEnabled: true},
	} {
		s.CreatedAt, s.UpdatedAt = now, now
		createServiceDirectly(t, db, s)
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
		if s.ID == testutil.ID("service-2") {
			t.Error("GetAllForMonitoring() returned service-2 which has monitoring disabled")
		}
	}

	// Verify service-2 (non-monitored) is NOT in the result
	for _, s := range result {
		if s.ID == testutil.ID("service-2") {
			t.Errorf("GetAllForMonitoring() should not return service with monitoring_enabled=false")
		}
	}
}

// TestServiceRepository_GetAllForMonitoring_GroupMonitoring tests that services
// in groups with monitoring disabled are excluded from GetAllForMonitoring
func TestServiceRepository_GetAllForMonitoring_GroupMonitoring(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	// Insert test groups
	now := time.Now()
	monitored := &models.Group{UserID: testutil.ID("user-1"), Name: "Monitored Group", Color: "#ff0000", MonitoringEnabled: true, CreatedAt: now, UpdatedAt: now}
	notMonitored := &models.Group{UserID: testutil.ID("user-1"), Name: "Non-Monitored Group", Color: "#00ff00", MonitoringEnabled: false, CreatedAt: now, UpdatedAt: now}
	createGroups(t, NewGroupRepository(db), monitored, notMonitored)

	// Insert test services
	// Service 1: In monitored group, service monitoring enabled -> SHOULD BE INCLUDED
	// Service 2: In non-monitored group, service monitoring enabled -> SHOULD BE EXCLUDED
	// Service 3: No group, service monitoring enabled -> SHOULD BE INCLUDED
	// Service 4: In monitored group, service monitoring disabled -> SHOULD BE EXCLUDED
	for _, s := range []*models.Service{
		{ID: testutil.ID("service-1"), Name: "Service in monitored group", URL: "https://example1.com", GroupID: &monitored.ID, MonitoringEnabled: true},
		{ID: testutil.ID("service-2"), Name: "Service in non-monitored group", URL: "https://example2.com", GroupID: &notMonitored.ID, MonitoringEnabled: true},
		{ID: testutil.ID("service-3"), Name: "Service with no group", URL: "https://example3.com", MonitoringEnabled: true},
		{ID: testutil.ID("service-4"), Name: "Disabled service in monitored group", URL: "https://example4.com", GroupID: &monitored.ID, MonitoringEnabled: false},
	} {
		s.UserID, s.Icon, s.Status, s.CreatedAt, s.UpdatedAt = testutil.ID("user-1"), "🔗", "online", now, now
		createServiceDirectly(t, db, s)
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
	if !returnedIDs[testutil.ID("service-1")] {
		t.Error("GetAllForMonitoring() should include service-1 (in monitored group)")
	}

	// Verify service-2 (in non-monitored group) is NOT included
	if returnedIDs[testutil.ID("service-2")] {
		t.Error("GetAllForMonitoring() should NOT include service-2 (in non-monitored group)")
	}

	// Verify service-3 (no group) IS included
	if !returnedIDs[testutil.ID("service-3")] {
		t.Error("GetAllForMonitoring() should include service-3 (no group)")
	}

	// Verify service-4 (monitoring disabled) is NOT included
	if returnedIDs[testutil.ID("service-4")] {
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
		ID:          testutil.ID("service-1"),
		UserID:      testutil.ID("user-1"),
		Name:        "Original Name",
		URL:         "https://original.com",
		Icon:        "🔗",
		Description: "Original description",
		Status:      models.StatusUnknown,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	createServiceDirectly(t, db, testService)
	stored, err := repo.GetByID(ctx, testutil.ID("service-1"))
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
				ID:        testutil.ID("service-1"),
				UserID:    testutil.ID("user-1"),
				BoardID:   testutil.ID("another-board"),
				Name:      "Stale Name",
				IconType:  stored.IconType,
				CardSize:  stored.CardSize,
				URL:       "https://stale.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
		{
			name: "Update existing service",
			service: &models.Service{
				ID:          testutil.ID("service-1"),
				UserID:      testutil.ID("user-1"),
				BoardID:     stored.BoardID,
				Name:        "Updated Name",
				URL:         "https://updated.com",
				Icon:        "⭐",
				IconType:    stored.IconType,
				CardSize:    stored.CardSize,
				Description: "Updated description",
				UpdatedAt:   time.Now(),
			},
			wantErr: false,
		},
		{
			name: "Update non-existent service",
			service: &models.Service{
				ID:        testutil.ID("non-existent"),
				UserID:    testutil.ID("user-1"),
				BoardID:   stored.BoardID,
				Name:      "Name",
				IconType:  stored.IconType,
				CardSize:  stored.CardSize,
				URL:       "https://example.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
		{
			name: "Update with wrong user ID (user isolation check)",
			service: &models.Service{
				ID:        testutil.ID("service-1"),
				UserID:    testutil.ID("wrong-user"),
				BoardID:   stored.BoardID,
				Name:      "Hacked Name",
				IconType:  stored.IconType,
				CardSize:  stored.CardSize,
				URL:       "https://hacked.com",
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Update(ctx, stored, tt.service)
			// A row that is not there, or not the user's, is not found
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
				t.Errorf("Update() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// Verify update was applied
	updated, err := repo.GetByID(ctx, testutil.ID("service-1"))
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
		ID: testutil.ID("service-1"), UserID: testutil.ID("user-1"), Name: "Plex", URL: "https://plex.lan", Icon: "🎬",
		Description: "Movies", Status: models.StatusUnknown, CardSize: models.CardSize2x1,
		MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	read, err := repo.GetByID(ctx, testutil.ID("service-1"))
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

	stored, err := repo.GetByID(ctx, testutil.ID("service-1"))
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
		ID: testutil.ID("service-1"), UserID: testutil.ID("user-1"), Name: "Plex", URL: "https://plex.lan", Icon: "🎬",
		Status: models.StatusUnknown, CardSize: models.CardSize2x1,
		MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	read, err := repo.GetByID(ctx, testutil.ID("service-1"))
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

	stored, err := repo.GetByID(ctx, testutil.ID("service-1"))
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
			ID:        testutil.ID("service-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-2"),
			UserID:    testutil.ID("user-2"),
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
			id:      testutil.ID("service-1"),
			userID:  testutil.ID("user-1"),
			wantErr: false,
		},
		{
			name:    "Delete service with wrong user (user isolation)",
			id:      testutil.ID("service-2"),
			userID:  testutil.ID("user-1"),
			wantErr: true,
		},
		{
			name:    "Delete non-existent service",
			id:      testutil.ID("non-existent"),
			userID:  testutil.ID("user-1"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Delete(ctx, tt.id, tt.userID)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
				t.Errorf("Delete() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// Verify service-1 was deleted
	_, err := repo.GetByID(ctx, testutil.ID("service-1"))
	if err != sql.ErrNoRows {
		t.Error("Delete() did not delete the service")
	}

	// Verify service-2 still exists (wrong user tried to delete)
	service2, err := repo.GetByID(ctx, testutil.ID("service-2"))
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
		ID:        testutil.ID("service-1"),
		UserID:    testutil.ID("user-1"),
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
			id:      testutil.ID("service-1"),
			status:  models.StatusOnline,
			wantErr: false,
		},
		{
			name:    "Update status to offline",
			id:      testutil.ID("service-1"),
			status:  models.StatusOffline,
			wantErr: false,
		},
		{
			name:    "Update status of non-existent service",
			id:      testutil.ID("non-existent"),
			status:  models.StatusOnline,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdateStatus(ctx, tt.id, tt.status)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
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
		ID:        testutil.ID("service-1"),
		UserID:    testutil.ID("user-1"),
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
			id:           testutil.ID("service-1"),
			status:       models.StatusOnline,
			responseTime: &responseTime50,
			wantErr:      false,
		},
		{
			name:         "Update with different response time",
			id:           testutil.ID("service-1"),
			status:       models.StatusOnline,
			responseTime: &responseTime200,
			wantErr:      false,
		},
		{
			name:         "Update with nil response time",
			id:           testutil.ID("service-1"),
			status:       models.StatusOffline,
			responseTime: nil,
			wantErr:      false,
		},
		{
			name:         "Update non-existent service",
			id:           testutil.ID("non-existent"),
			status:       models.StatusOnline,
			responseTime: &responseTime50,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdateStatusWithResponseTime(ctx, tt.id, tt.status, tt.responseTime)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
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
			ID:        testutil.ID("service-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-2"),
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  1,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-3"),
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Service 3",
			URL:       "https://example3.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  2,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-4"),
			UserID:    testutil.ID("user-2"),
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
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				testutil.ID("service-1"): 2,
				testutil.ID("service-2"): 0,
				testutil.ID("service-3"): 1,
			},
			wantErr: false,
		},
		{
			name:   "Update single service position",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				testutil.ID("service-1"): 5,
			},
			wantErr: false,
		},
		{
			name:   "Attempt to update another user's service (security check)",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				testutil.ID("service-4"): 10,
			},
			wantErr: true,
		},
		{
			name:   "Update non-existent service",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				testutil.ID("non-existent"): 0,
			},
			wantErr: true,
		},
		{
			name:      "Empty positions map",
			userID:    testutil.ID("user-1"),
			positions: map[string]int{},
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdatePositions(ctx, tt.userID, tt.positions)
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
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
			ID:        testutil.ID("service-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-2"),
			UserID:    testutil.ID("user-1"),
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
		testutil.ID("service-1"):    10,
		testutil.ID("non-existent"): 20,
	}

	err := repo.UpdatePositions(ctx, testutil.ID("user-1"), positions)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("UpdatePositions() error = %v for partial invalid update, want sql.ErrNoRows", err)
	}

	// Verify rollback
	service1, err := repo.GetByID(ctx, testutil.ID("service-1"))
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
			ID:        testutil.ID("service-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "Third",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  2,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("service-2"),
			UserID:    testutil.ID("user-1"),
			Name:      "First",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			ID:        testutil.ID("service-3"),
			UserID:    testutil.ID("user-1"),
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

	result, err := repo.GetAllByUserID(ctx, testutil.ID("user-1"))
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
