package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"github.com/nimbus/backend/internal/testutil"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"

	_ "github.com/mattn/go-sqlite3"
)

// setupTestDB creates an in-memory SQLite database for testing
func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}

	schema := `
		CREATE TABLE IF NOT EXISTS groups (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			name TEXT NOT NULL,
			color TEXT DEFAULT '#3B82F6',
			position INTEGER DEFAULT 0,
			is_default INTEGER DEFAULT 0,
			monitoring_enabled INTEGER DEFAULT 1,
			tile_style TEXT NOT NULL DEFAULT 'cards',
			created_at TIMESTAMP NOT NULL,
			updated_at TIMESTAMP NOT NULL
		);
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

// createServiceDirectly inserts a service for testing
func createServiceDirectly(t *testing.T, db *sql.DB, service *models.Service) {
	query := `
		INSERT INTO services (id, user_id, name, url, icon, icon_type, icon_image_path, description, status, response_time, position, card_size, group_id, monitoring_enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	iconType := service.IconType
	if iconType == "" {
		iconType = models.IconTypeEmoji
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
		service.IconImagePath,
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

func TestServiceHandler_ReorderServices(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	// Create test services
	services := []*models.Service{
		{
			ID:        "11111111-1111-1111-1111-111111111111",
			UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			Name:      "Service 1",
			URL:       "https://example1.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  0,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "22222222-2222-2222-2222-222222222222",
			UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			Name:      "Service 2",
			URL:       "https://example2.com",
			Icon:      "🔗",
			Status:    models.StatusUnknown,
			Position:  1,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        "33333333-3333-3333-3333-333333333333",
			UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc2",
			Name:      "Service 3",
			URL:       "https://example3.com",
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
		name           string
		userID         string
		requestBody    models.ServiceReorderRequest
		expectedStatus int
		expectError    bool
	}{
		{
			name:   "Successfully reorder services",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "11111111-1111-1111-1111-111111111111", Position: 1},
					{ID: "22222222-2222-2222-2222-222222222222", Position: 0},
				},
			},
			expectedStatus: http.StatusOK,
			expectError:    false,
		},
		{
			name:   "Reorder single service",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "11111111-1111-1111-1111-111111111111", Position: 5},
				},
			},
			expectedStatus: http.StatusOK,
			expectError:    false,
		},
		{
			name:   "Attempt to reorder another user's service",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "33333333-3333-3333-3333-333333333333", Position: 10},
				},
			},
			expectedStatus: http.StatusNotFound,
			expectError:    true,
		},
		{
			name:   "Empty service ID",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "", Position: 0},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Negative position",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "11111111-1111-1111-1111-111111111111", Position: -1},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Position above the tile limit",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					{ID: "11111111-1111-1111-1111-111111111111", Position: 2147483647},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Empty services array",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{},
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Non-existent service",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceReorderRequest{
				Services: []models.ServicePosition{
					// Valid UUID format, but no service with this ID exists.
					{ID: "99999999-9999-9999-9999-999999999999", Position: 0},
				},
			},
			expectedStatus: http.StatusNotFound,
			expectError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()

			// Setup route with auth middleware mock
			app.Put("/services/reorder", func(c *fiber.Ctx) error {
				// Mock authentication by setting user_id in locals
				c.Locals("user_id", tt.userID)
				return handler.ReorderServices(c)
			})

			// Create request
			bodyJSON, _ := json.Marshal(tt.requestBody)
			req := httptest.NewRequest(http.MethodPut, "/services/reorder", bytes.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")

			// Execute request
			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			// Check status code
			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}

			// Verify positions were updated correctly (if success expected)
			if !tt.expectError && resp.StatusCode == http.StatusOK {
				ctx := context.Background()
				for _, sp := range tt.requestBody.Services {
					service, err := serviceRepo.GetByID(ctx, sp.ID)
					if err != nil {
						t.Fatalf("Failed to retrieve service %s: %v", sp.ID, err)
					}
					if service.Position != sp.Position {
						t.Errorf("Service %s position = %d, want %d", sp.ID, service.Position, sp.Position)
					}
				}
			}
		})
	}
}

func TestServiceHandler_ReorderServices_NoAuth(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	app := fiber.New()

	// Setup route WITHOUT setting user_id in locals (no auth)
	app.Put("/services/reorder", handler.ReorderServices)

	requestBody := models.ServiceReorderRequest{
		Services: []models.ServicePosition{
			{ID: "11111111-1111-1111-1111-111111111111", Position: 0},
		},
	}

	bodyJSON, _ := json.Marshal(requestBody)
	req := httptest.NewRequest(http.MethodPut, "/services/reorder", bytes.NewReader(bodyJSON))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Expected status %d for unauthenticated request, got %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

func TestServiceHandler_ReorderServices_InvalidJSON(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	app := fiber.New()

	app.Put("/services/reorder", func(c *fiber.Ctx) error {
		c.Locals("user_id", "cccccccc-cccc-cccc-cccc-ccccccccccc1")
		return handler.ReorderServices(c)
	})

	// Invalid JSON
	req := httptest.NewRequest(http.MethodPut, "/services/reorder", bytes.NewReader([]byte("invalid json")))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Expected status %d for invalid JSON, got %d", http.StatusBadRequest, resp.StatusCode)
	}
}
func TestServiceHandler_CreateService(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	tests := []struct {
		name           string
		userID         string
		requestBody    models.ServiceCreateRequest
		expectedStatus int
		expectError    bool
	}{
		{
			name:   "Missing name",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				URL: "https://example.com",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Missing URL",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: "Test Service",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Invalid URL format",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: "Test Service",
				URL:  "not-a-valid-url",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Name longer than the column",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: strings.Repeat("a", models.MaxServiceNameLen+1),
				URL:  "https://example.com",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Icon longer than the column",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: "Test Service",
				URL:  "https://example.com",
				Icon: strings.Repeat("a", models.MaxServiceIconLen+1),
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			// The URL becomes a link on the tile: a script URL would be stored XSS
			name:   "javascript URL",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: "Test Service",
				URL:  "javascript://example.com/%0aalert(1)",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:   "Cloud metadata URL",
			userID: "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			requestBody: models.ServiceCreateRequest{
				Name: "Test Service",
				URL:  "http://169.254.169.254/latest/meta-data/",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			app.Post("/services", func(c *fiber.Ctx) error {
				c.Locals("user_id", tt.userID)
				return handler.CreateService(c)
			})

			bodyJSON, _ := json.Marshal(tt.requestBody)
			req := httptest.NewRequest(http.MethodPost, "/services", bytes.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}
		})
	}
}

func TestServiceHandler_GetServices(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	// Create test services for user-1
	createServiceDirectly(t, db, &models.Service{
		ID:        "11111111-1111-1111-1111-111111111111",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:      "Service 1",
		URL:       "https://example1.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	createServiceDirectly(t, db, &models.Service{
		ID:        "22222222-2222-2222-2222-222222222222",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:      "Service 2",
		URL:       "https://example2.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	app := fiber.New()
	app.Get("/services", func(c *fiber.Ctx) error {
		c.Locals("user_id", "cccccccc-cccc-cccc-cccc-ccccccccccc1")
		return handler.GetServices(c)
	})

	req := httptest.NewRequest(http.MethodGet, "/services", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, resp.StatusCode)
	}
}

func TestServiceHandler_DeleteService(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	createServiceDirectly(t, db, &models.Service{
		ID:        "11111111-1111-1111-1111-111111111111",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:      "Service 1",
		URL:       "https://example1.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	tests := []struct {
		name           string
		userID         string
		serviceID      string
		expectedStatus int
	}{
		{
			name:           "Successfully delete service",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID:      "11111111-1111-1111-1111-111111111111",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Delete non-existent service",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID:      "99999999-9999-9999-9999-999999999999",
			expectedStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			app.Delete("/services/:id", func(c *fiber.Ctx) error {
				c.Locals("user_id", tt.userID)
				return handler.DeleteService(c)
			})

			req := httptest.NewRequest(http.MethodDelete, "/services/"+tt.serviceID, nil)
			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}
		})
	}
}

// Services of any user can point at the same uploaded file: deleting or
// re-iconing one removes it only once that is saved and no service uses it
func TestServiceHandler_RemovesIconFileOnlyWhenUnused(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	cleanUploadDir(t)
	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)
	handler.SetIcons(services.NewDashboardTransferService(services.DashboardTransferDeps{
		Dashboard: repository.NewDashboardRepository(db),
		Images:    NewUploadStore(nil),
	}))

	const owner, other = "cccccccc-cccc-cccc-cccc-ccccccccccc1", "cccccccc-cccc-cccc-cccc-ccccccccccc2"
	if err := os.MkdirAll(UploadDir, 0o755); err != nil {
		t.Fatal(err)
	}
	add := func(id, userID, file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(UploadDir, file), validPNG, 0o644); err != nil {
			t.Fatal(err)
		}
		createServiceDirectly(t, db, &models.Service{
			ID: id, UserID: userID, Name: "Service", URL: "https://example.com", Icon: "🔗",
			IconType: models.IconTypeImageUpload, IconImagePath: file, Status: models.StatusUnknown,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
	}
	add("11111111-1111-1111-1111-111111111111", owner, "shared.png")
	add("22222222-2222-2222-2222-222222222222", owner, "shared.png")
	add("33333333-3333-3333-3333-333333333333", other, "shared.png")
	add("44444444-4444-4444-4444-444444444444", owner, "edited.png")
	add("55555555-5555-5555-5555-555555555555", owner, "deleted.png")

	send := func(method, id, body string) int {
		t.Helper()
		app := fiber.New()
		app.Put("/services/:id", func(c *fiber.Ctx) error {
			c.Locals("user_id", owner)
			return handler.UpdateService(c)
		})
		app.Delete("/services/:id", func(c *fiber.Ctx) error {
			c.Locals("user_id", owner)
			return handler.DeleteService(c)
		})
		req := httptest.NewRequest(method, "/services/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("Failed to execute request: %v", err)
		}
		return resp.StatusCode
	}
	exists := func(file string) bool {
		_, err := os.Stat(filepath.Join(UploadDir, file))
		return err == nil
	}
	const toEmoji = `{"icon_type":"emoji","icon":"🔥"}`

	if status := send(http.MethodPut, "44444444-4444-4444-4444-444444444444", `{"icon_type":"emoji","icon":"🔥","card_size":"9x9"}`); status != http.StatusBadRequest {
		t.Fatalf("an invalid card_size got %d", status)
	}
	if !exists("edited.png") {
		t.Error("an icon change that was not saved removed the file")
	}

	// Another user's service still uses shared.png after both of the owner's let go
	if status := send(http.MethodPut, "11111111-1111-1111-1111-111111111111", toEmoji); status != http.StatusOK {
		t.Fatalf("icon change got %d", status)
	}
	if status := send(http.MethodDelete, "22222222-2222-2222-2222-222222222222", ""); status != http.StatusOK {
		t.Fatalf("delete got %d", status)
	}
	if !exists("shared.png") {
		t.Error("a file another service uses was removed")
	}

	if status := send(http.MethodPut, "44444444-4444-4444-4444-444444444444", toEmoji); status != http.StatusOK {
		t.Fatalf("icon change got %d", status)
	}
	if status := send(http.MethodDelete, "55555555-5555-5555-5555-555555555555", ""); status != http.StatusOK {
		t.Fatalf("delete got %d", status)
	}
	if exists("edited.png") || exists("deleted.png") {
		t.Errorf("files no service uses were kept: edited.png %v, deleted.png %v", exists("edited.png"), exists("deleted.png"))
	}
}

func TestServiceHandler_UpdateService(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	// Create test service
	createServiceDirectly(t, db, &models.Service{
		ID:        "11111111-1111-1111-1111-111111111111",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:      "Service 1",
		URL:       "https://example1.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CardSize:  models.CardSize2x1,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	// Create service owned by different user
	createServiceDirectly(t, db, &models.Service{
		ID:        "22222222-2222-2222-2222-222222222222",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc2",
		Name:      "Service 2",
		URL:       "https://example2.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	tests := []struct {
		name           string
		userID         string
		serviceID      string
		requestBody    models.ServiceUpdateRequest
		expectedStatus int
		expectError    bool
	}{
		{
			name:      "Successfully update service with valid card_size",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "11111111-1111-1111-1111-111111111111",
			requestBody: models.ServiceUpdateRequest{
				Name:     "Updated Service",
				URL:      "https://updated.com",
				CardSize: models.CardSize2x2,
			},
			expectedStatus: http.StatusOK,
			expectError:    false,
		},
		{
			name:      "Update service with 1x1 card size",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "11111111-1111-1111-1111-111111111111",
			requestBody: models.ServiceUpdateRequest{
				Name:     "Updated Service",
				URL:      "https://updated.com",
				CardSize: models.CardSize1x1,
			},
			expectedStatus: http.StatusOK,
			expectError:    false,
		},
		{
			name:      "Update with invalid card_size",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "11111111-1111-1111-1111-111111111111",
			requestBody: models.ServiceUpdateRequest{
				Name:     "Updated Service",
				URL:      "https://updated.com",
				CardSize: "3x3", // Invalid size
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:      "Update preserves card_size when not provided",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "11111111-1111-1111-1111-111111111111",
			requestBody: models.ServiceUpdateRequest{
				Name: "Updated Service",
				URL:  "https://updated.com",
				// CardSize not provided - should preserve existing
			},
			expectedStatus: http.StatusOK,
			expectError:    false,
		},
		{
			name:      "Update to a javascript URL",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "11111111-1111-1111-1111-111111111111",
			requestBody: models.ServiceUpdateRequest{
				Name: "Updated Service",
				URL:  "javascript://example.com/%0aalert(1)",
			},
			expectedStatus: http.StatusBadRequest,
			expectError:    true,
		},
		{
			name:      "Attempt to update another user's service",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "22222222-2222-2222-2222-222222222222",
			requestBody: models.ServiceUpdateRequest{
				Name:     "Updated Service",
				URL:      "https://updated.com",
				CardSize: models.CardSize1x1,
			},
			expectedStatus: http.StatusForbidden,
			expectError:    true,
		},
		{
			name:      "Update non-existent service",
			userID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID: "99999999-9999-9999-9999-999999999999",
			requestBody: models.ServiceUpdateRequest{
				Name: "Updated Service",
				URL:  "https://updated.com",
			},
			expectedStatus: http.StatusNotFound,
			expectError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			app.Put("/services/:id", func(c *fiber.Ctx) error {
				c.Locals("user_id", tt.userID)
				return handler.UpdateService(c)
			})

			bodyJSON, _ := json.Marshal(tt.requestBody)
			req := httptest.NewRequest(http.MethodPut, "/services/"+tt.serviceID, bytes.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}

			// Verify card_size was updated correctly (if success expected)
			if !tt.expectError && resp.StatusCode == http.StatusOK && tt.requestBody.CardSize != "" {
				service, err := serviceRepo.GetByID(context.Background(), tt.serviceID)
				if err != nil {
					t.Fatalf("Failed to retrieve service: %v", err)
				}
				if service.CardSize != tt.requestBody.CardSize {
					t.Errorf("Service card_size = %s, want %s", service.CardSize, tt.requestBody.CardSize)
				}
			}
		})
	}
}

// TestServiceHandler_UpdateService_PreservesGroupID covers a regression where
// resizing a card sent a PUT without group_id and the handler wiped the
// existing group assignment. The contract is:
//
//	group_id omitted (nil pointer)   -> preserve existing
//	group_id == ""  (empty string)   -> clear the group
//	group_id == "<uuid>"             -> set to that group (must be owned by user)
func TestServiceHandler_UpdateService_PreservesGroupID(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	groupRepo := repository.NewGroupRepository(db)
	handler := NewServiceHandler(serviceRepo, groupRepo, nil, nil)

	userID := "cccccccc-cccc-cccc-cccc-ccccccccccc1"
	groupID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"
	serviceID := "11111111-1111-1111-1111-111111111111"

	createGroupDirectly(t, db, &models.Group{
		ID:                groupID,
		UserID:            userID,
		Name:              "My Group",
		Color:             "#3B82F6",
		Position:          0,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	})

	createServiceDirectly(t, db, &models.Service{
		ID:        serviceID,
		UserID:    userID,
		Name:      "Service",
		URL:       "https://example.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CardSize:  models.CardSize2x1,
		GroupID:   &groupID,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	put := func(t *testing.T, body []byte) *http.Response {
		t.Helper()
		app := fiber.New()
		app.Put("/services/:id", func(c *fiber.Ctx) error {
			c.Locals("user_id", userID)
			return handler.UpdateService(c)
		})
		req := httptest.NewRequest(http.MethodPut, "/services/"+serviceID, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("Failed to execute request: %v", err)
		}
		return resp
	}

	currentGroupID := func(t *testing.T) *string {
		t.Helper()
		svc, err := serviceRepo.GetByID(context.Background(), serviceID)
		if err != nil {
			t.Fatalf("Failed to retrieve service: %v", err)
		}
		return svc.GroupID
	}

	t.Run("omitting group_id preserves the existing assignment", func(t *testing.T) {
		// PUT body intentionally omits group_id (mirrors the dashboard
		// resize PUT before the fix).
		body := []byte(`{"name":"Service","url":"https://example.com","card_size":"2x2"}`)
		resp := put(t, body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		gid := currentGroupID(t)
		if gid == nil || *gid != groupID {
			t.Errorf("group_id was wiped: got %v, want %q", gid, groupID)
		}
	})

	t.Run("explicit empty string clears the group", func(t *testing.T) {
		body := []byte(`{"name":"Service","url":"https://example.com","group_id":""}`)
		resp := put(t, body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		if gid := currentGroupID(t); gid != nil {
			t.Errorf("group_id should be nil after clear, got %q", *gid)
		}
	})

	t.Run("setting group_id restores the assignment", func(t *testing.T) {
		body := []byte(`{"name":"Service","url":"https://example.com","group_id":"` + groupID + `"}`)
		resp := put(t, body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		gid := currentGroupID(t)
		if gid == nil || *gid != groupID {
			t.Errorf("group_id not restored: got %v, want %q", gid, groupID)
		}
	})

	t.Run("omitting group_id after a clear keeps it cleared", func(t *testing.T) {
		// First clear, then omit — should remain cleared (preserve nil).
		clearBody := []byte(`{"name":"Service","url":"https://example.com","group_id":""}`)
		if resp := put(t, clearBody); resp.StatusCode != http.StatusOK {
			t.Fatalf("Setup clear failed: %d", resp.StatusCode)
		}
		omitBody := []byte(`{"name":"Service","url":"https://example.com","card_size":"2x1"}`)
		resp := put(t, omitBody)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		if gid := currentGroupID(t); gid != nil {
			t.Errorf("group_id should remain cleared, got %q", *gid)
		}
	})
}

// A resize or a group move sends only its own field, so it cannot write back
// a name or URL it read before an edit landed
func TestServiceHandler_UpdateService_PartialBody(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	groupRepo := repository.NewGroupRepository(db)
	handler := NewServiceHandler(serviceRepo, groupRepo, nil, nil)

	userID := "cccccccc-cccc-cccc-cccc-ccccccccccc1"
	groupID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1"
	serviceID := "11111111-1111-1111-1111-111111111111"

	createGroupDirectly(t, db, &models.Group{
		ID: groupID, UserID: userID, Name: "My Group", Color: "#3B82F6",
		MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	createServiceDirectly(t, db, &models.Service{
		ID: serviceID, UserID: userID, Name: "Service", URL: "https://example.com",
		Icon: "🔗", Description: "Media", Status: models.StatusUnknown,
		CardSize: models.CardSize2x1, GroupID: &groupID,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})

	put := func(t *testing.T, body string) int {
		t.Helper()
		app := fiber.New()
		app.Put("/services/:id", func(c *fiber.Ctx) error {
			c.Locals("user_id", userID)
			return handler.UpdateService(c)
		})
		req := httptest.NewRequest(http.MethodPut, "/services/"+serviceID, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("Failed to execute request: %v", err)
		}
		return resp.StatusCode
	}
	stored := func(t *testing.T) *models.Service {
		t.Helper()
		svc, err := serviceRepo.GetByID(context.Background(), serviceID)
		if err != nil {
			t.Fatalf("Failed to retrieve service: %v", err)
		}
		return svc
	}

	t.Run("card_size alone keeps every other field", func(t *testing.T) {
		if status := put(t, `{"card_size":"2x2"}`); status != http.StatusOK {
			t.Fatalf("Expected 200, got %d", status)
		}
		svc := stored(t)
		if svc.CardSize != models.CardSize2x2 {
			t.Errorf("card_size = %q, want 2x2", svc.CardSize)
		}
		if svc.Name != "Service" || svc.URL != "https://example.com" || svc.Description != "Media" {
			t.Errorf("fields changed: name %q, url %q, description %q", svc.Name, svc.URL, svc.Description)
		}
		if svc.GroupID == nil || *svc.GroupID != groupID {
			t.Errorf("group_id changed: %v", svc.GroupID)
		}
	})

	t.Run("a name or url sent empty is rejected", func(t *testing.T) {
		for _, body := range []string{
			`{"name":"","card_size":"1x1"}`,
			`{"url":"","card_size":"1x1"}`,
			`{"name":"","url":"https://example.com"}`,
		} {
			if status := put(t, body); status != http.StatusBadRequest {
				t.Errorf("%s: expected 400, got %d", body, status)
			}
		}
		if svc := stored(t); svc.Name != "Service" || svc.CardSize != models.CardSize2x2 {
			t.Errorf("a rejected update changed the service: %q %q", svc.Name, svc.CardSize)
		}
	})

	t.Run("group_id alone clears only the group", func(t *testing.T) {
		if status := put(t, `{"group_id":""}`); status != http.StatusOK {
			t.Fatalf("Expected 200, got %d", status)
		}
		svc := stored(t)
		if svc.GroupID != nil {
			t.Errorf("group_id should be nil, got %q", *svc.GroupID)
		}
		if svc.Name != "Service" || svc.Description != "Media" || svc.CardSize != models.CardSize2x2 {
			t.Errorf("fields changed: %q %q %q", svc.Name, svc.Description, svc.CardSize)
		}
	})

	t.Run("a description sent empty is cleared", func(t *testing.T) {
		body := `{"name":"Renamed","url":"https://example.com","description":""}`
		if status := put(t, body); status != http.StatusOK {
			t.Fatalf("Expected 200, got %d", status)
		}
		if svc := stored(t); svc.Name != "Renamed" || svc.Description != "" {
			t.Errorf("name %q, description %q", svc.Name, svc.Description)
		}
	})

	// Writing back what was read would undo an edit saved meanwhile
	t.Run("a resize or a group move writes only its own column", func(t *testing.T) {
		if _, err := db.Exec(`CREATE TRIGGER keep_edits BEFORE UPDATE OF name, url, icon, icon_type, icon_image_path, description, integration_id, monitoring_enabled ON services
			BEGIN SELECT RAISE(ABORT, 'an edit was overwritten'); END`); err != nil {
			t.Fatalf("Failed to create trigger: %v", err)
		}
		for _, body := range []string{`{"card_size":"1x1"}`, `{"group_id":"` + groupID + `"}`} {
			if status := put(t, body); status != http.StatusOK {
				t.Errorf("%s: expected 200, got %d", body, status)
			}
		}
		if svc := stored(t); svc.CardSize != models.CardSize1x1 || svc.GroupID == nil || *svc.GroupID != groupID {
			t.Errorf("card_size %q, group_id %v", svc.CardSize, svc.GroupID)
		}
	})
}

// icon_type and icon_image_path are checked as a pair: an edit of one saved
// after another request changed the other must not split them
func TestServiceHandler_UpdateService_IconPairStaysValid(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	ctx := context.Background()
	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	userID := "cccccccc-cccc-cccc-cccc-ccccccccccc1"
	serviceID := "11111111-1111-1111-1111-111111111111"
	createServiceDirectly(t, db, &models.Service{
		ID: serviceID, UserID: userID, Name: "Service", URL: "https://example.com",
		Icon: "🔗", IconType: models.IconTypeImageUpload, IconImagePath: "a.png",
		Status: models.StatusUnknown, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	read, err := serviceRepo.GetByID(ctx, serviceID)
	if err != nil {
		t.Fatalf("Failed to retrieve service: %v", err)
	}

	// One tab switches to an image URL, another that read the service before
	// uploads a new image
	toURL := *read
	toURL.IconType, toURL.IconImagePath = models.IconTypeImageURL, "https://example.com/y.png"
	if err := serviceRepo.Update(ctx, read, &toURL); err != nil {
		t.Fatalf("Failed to update service: %v", err)
	}
	upload := *read
	upload.IconImagePath = "c.png"
	if err := serviceRepo.Update(ctx, read, &upload); err != nil {
		t.Fatalf("Failed to update service: %v", err)
	}

	app := fiber.New()
	app.Put("/services/:id", func(c *fiber.Ctx) error {
		c.Locals("user_id", userID)
		return handler.UpdateService(c)
	})
	req := httptest.NewRequest(http.MethodPut, "/services/"+serviceID, strings.NewReader(`{"card_size":"1x1"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		stored, _ := serviceRepo.GetByID(ctx, serviceID)
		t.Fatalf("a resize got %d with icon %q %q", resp.StatusCode, stored.IconType, stored.IconImagePath)
	}
}

func TestServiceHandler_UpdateService_NoAuth(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	app := fiber.New()
	app.Put("/services/:id", handler.UpdateService)

	requestBody := models.ServiceUpdateRequest{
		Name:     "Updated Service",
		URL:      "https://updated.com",
		CardSize: models.CardSize1x1,
	}

	bodyJSON, _ := json.Marshal(requestBody)
	req := httptest.NewRequest(http.MethodPut, "/services/service-1", bytes.NewReader(bodyJSON))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Expected status %d for unauthenticated request, got %d", http.StatusUnauthorized, resp.StatusCode)
	}
}

func TestServiceHandler_CreateService_GroupValidation(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	groupRepo := repository.NewGroupRepository(db)
	handler := NewServiceHandler(serviceRepo, groupRepo, nil, nil)

	// Create a group for user-1
	createGroupDirectly(t, db, &models.Group{
		ID:                "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1",
		UserID:            "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:              "User 1 Group",
		Color:             "#3B82F6",
		Position:          0,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	})

	// Create a group for user-2
	createGroupDirectly(t, db, &models.Group{
		ID:                "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa2",
		UserID:            "cccccccc-cccc-cccc-cccc-ccccccccccc2",
		Name:              "User 2 Group",
		Color:             "#3B82F6",
		Position:          0,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	})

	// Note: "Create service with valid group_id" test case is not included because
	// the ServiceRepository uses PostgreSQL-specific SQL that doesn't work with SQLite.
	// The UpdateService tests cover the valid group case.
	tests := []struct {
		name           string
		userID         string
		groupID        string
		expectedStatus int
	}{
		{
			name:           "Create service with non-existent group_id",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			groupID:        "88888888-8888-8888-8888-888888888888",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Create service with group_id belonging to another user",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			groupID:        "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa2",
			expectedStatus: http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			app.Post("/services", func(c *fiber.Ctx) error {
				c.Locals("user_id", tt.userID)
				return handler.CreateService(c)
			})

			requestBody := models.ServiceCreateRequest{
				Name:    "Test Service",
				URL:     "https://example.com",
				GroupID: &tt.groupID,
			}

			bodyJSON, _ := json.Marshal(requestBody)
			req := httptest.NewRequest(http.MethodPost, "/services", bytes.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}
		})
	}
}

func TestServiceHandler_UpdateService_GroupValidation(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	groupRepo := repository.NewGroupRepository(db)
	handler := NewServiceHandler(serviceRepo, groupRepo, nil, nil)

	// Create groups
	createGroupDirectly(t, db, &models.Group{
		ID:                "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1",
		UserID:            "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:              "User 1 Group",
		Color:             "#3B82F6",
		Position:          0,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	})

	createGroupDirectly(t, db, &models.Group{
		ID:                "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa2",
		UserID:            "cccccccc-cccc-cccc-cccc-ccccccccccc2",
		Name:              "User 2 Group",
		Color:             "#3B82F6",
		Position:          0,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	})

	// Create test service
	createServiceDirectly(t, db, &models.Service{
		ID:        "11111111-1111-1111-1111-111111111111",
		UserID:    "cccccccc-cccc-cccc-cccc-ccccccccccc1",
		Name:      "Test Service",
		URL:       "https://example.com",
		Icon:      "🔗",
		Status:    models.StatusUnknown,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	})

	tests := []struct {
		name           string
		userID         string
		serviceID      string
		groupID        string
		expectedStatus int
	}{
		{
			name:           "Update service with valid group_id",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID:      "11111111-1111-1111-1111-111111111111",
			groupID:        "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa1",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Update service with non-existent group_id",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID:      "11111111-1111-1111-1111-111111111111",
			groupID:        "88888888-8888-8888-8888-888888888888",
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "Update service with group_id belonging to another user",
			userID:         "cccccccc-cccc-cccc-cccc-ccccccccccc1",
			serviceID:      "11111111-1111-1111-1111-111111111111",
			groupID:        "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaa2",
			expectedStatus: http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := fiber.New()
			app.Put("/services/:id", func(c *fiber.Ctx) error {
				c.Locals("user_id", tt.userID)
				return handler.UpdateService(c)
			})

			requestBody := models.ServiceUpdateRequest{
				Name:    "Updated Service",
				URL:     "https://updated.com",
				GroupID: &tt.groupID,
			}

			bodyJSON, _ := json.Marshal(requestBody)
			req := httptest.NewRequest(http.MethodPut, "/services/"+tt.serviceID, bytes.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("Failed to execute request: %v", err)
			}

			if resp.StatusCode != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, resp.StatusCode)
			}
		})
	}
}

func TestServiceHandler_CreateService_NilGroupRepo(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	serviceRepo := repository.NewServiceRepository(db)
	// Create handler with nil groupRepo to test defensive nil guard
	handler := NewServiceHandler(serviceRepo, nil, nil, nil)

	app := fiber.New()
	app.Post("/services", func(c *fiber.Ctx) error {
		c.Locals("user_id", "cccccccc-cccc-cccc-cccc-ccccccccccc1")
		return handler.CreateService(c)
	})

	groupID := "any-group-id"
	requestBody := models.ServiceCreateRequest{
		Name:    "Test Service",
		URL:     "https://example.com",
		GroupID: &groupID,
	}

	bodyJSON, _ := json.Marshal(requestBody)
	req := httptest.NewRequest(http.MethodPost, "/services", bytes.NewReader(bodyJSON))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Failed to execute request: %v", err)
	}

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("Expected status %d when groupRepo is nil, got %d", http.StatusInternalServerError, resp.StatusCode)
	}
}
