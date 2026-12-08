package services

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

// addUser inserts a user with a password login; most rows hang on one
func addUser(t *testing.T, db *sql.DB, id, role string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO users (id, email, name, password, role) VALUES ($1, $2, 'User', 'x', $3)`, id, id+"@example.com", role)
	require.NoError(t, err)
}
