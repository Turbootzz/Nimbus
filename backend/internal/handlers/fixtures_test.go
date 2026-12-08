package handlers

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
)

// Fixtures for the tests of this package, on the real schema (testutil.DB).
// They insert rows as given, ids and positions included, where the
// repositories would choose their own.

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
