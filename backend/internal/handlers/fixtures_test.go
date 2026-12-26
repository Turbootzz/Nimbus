package handlers

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/testutil"
)

// Fixtures for the tests of this package, on the real schema (testutil.DB).
// They insert rows as given, ids and positions included, where the
// repositories would choose their own.

// setupTestDB gives a database with the two users most tests here use
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	addUser(t, db, "cccccccc-cccc-cccc-cccc-ccccccccccc1")
	addUser(t, db, "cccccccc-cccc-cccc-cccc-ccccccccccc2")
	return db
}

// addUser inserts a local user with this id
func addUser(t testing.TB, db *sql.DB, id string) {
	t.Helper()
	insertUser(t, db, &models.User{ID: id})
}

// insertUser inserts the user as given. What is left empty becomes a local
// user with a password, role "user" and an email made from the id.
func insertUser(t testing.TB, db *sql.DB, user *models.User) {
	t.Helper()
	if user.Provider == "" {
		user.Provider = "local"
	}
	if user.Role == "" {
		user.Role = "user"
	}
	if user.Email == "" {
		user.Email = user.ID + "@example.com"
	}
	if user.Name == "" {
		user.Name = "Test User"
	}
	if user.Password == nil && user.Provider == "local" {
		hash := "hash"
		user.Password = &hash
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now()
	}
	if user.UpdatedAt.IsZero() {
		user.UpdatedAt = user.CreatedAt
	}
	_, err := db.Exec(`
		INSERT INTO users (id, email, name, password, role, provider, provider_id, avatar_url, email_verified, created_at, updated_at, last_activity_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		user.ID, user.Email, user.Name, user.Password, user.Role, user.Provider, user.ProviderID, user.AvatarURL,
		user.EmailVerified, user.CreatedAt, user.UpdatedAt, user.LastActivityAt)
	if err != nil {
		t.Fatalf("Failed to insert user: %v", err)
	}
}

// defaultBoard returns the id of the user's default board, creating it
func defaultBoard(t testing.TB, db *sql.DB, userID string) string {
	t.Helper()
	board, err := repository.NewBoardRepository(db).EnsureDefault(context.Background(), userID)
	if err != nil {
		t.Fatalf("Failed to get the default board: %v", err)
	}
	return board.ID
}

// insertGroup inserts the group as given, on its user's default board when
// it names no board. Monitoring is on, the schema's default, whatever
// MonitoringEnabled says: false can't be told from left out. A test of a
// group with monitoring off switches it off with an UPDATE after this.
func insertGroup(t testing.TB, db *sql.DB, group *models.Group) {
	t.Helper()
	group.MonitoringEnabled = true
	if group.BoardID == "" {
		group.BoardID = defaultBoard(t, db, group.UserID)
	}
	if group.TileStyle == "" {
		group.TileStyle = "cards"
	}
	if group.CreatedAt.IsZero() {
		group.CreatedAt, group.UpdatedAt = time.Now(), time.Now()
	}
	_, err := db.Exec(`
		INSERT INTO groups (id, user_id, board_id, name, color, position, is_default, monitoring_enabled, tile_style, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		group.ID, group.UserID, group.BoardID, group.Name, group.Color, group.Position, group.IsDefault,
		group.MonitoringEnabled, group.TileStyle, group.CreatedAt, group.UpdatedAt)
	if err != nil {
		t.Fatalf("Failed to insert group: %v", err)
	}
}

// insertService inserts the service as given, on its user's default board
// when it names no board. Monitoring is on, the schema's default, whatever
// MonitoringEnabled says: false can't be told from left out. A test of a
// service with monitoring off switches it off with an UPDATE after this.
func insertService(t testing.TB, db *sql.DB, service *models.Service) {
	t.Helper()
	service.MonitoringEnabled = true
	if service.BoardID == "" {
		service.BoardID = defaultBoard(t, db, service.UserID)
	}
	if service.IconType == "" {
		service.IconType = models.IconTypeEmoji
	}
	if service.CardSize == "" {
		service.CardSize = models.DefaultCardSize
	}
	if service.CreatedAt.IsZero() {
		service.CreatedAt, service.UpdatedAt = time.Now(), time.Now()
	}
	_, err := db.Exec(`
		INSERT INTO services (id, user_id, board_id, name, url, icon, icon_type, icon_image_path, description, status, response_time,
			position, card_size, group_id, integration_id, monitoring_enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
		service.ID, service.UserID, service.BoardID, service.Name, service.URL, service.Icon, service.IconType, service.IconImagePath,
		service.Description, service.Status, service.ResponseTime, service.Position, service.CardSize, service.GroupID,
		service.IntegrationID, service.MonitoringEnabled, service.CreatedAt, service.UpdatedAt)
	if err != nil {
		t.Fatalf("Failed to insert service: %v", err)
	}
}
