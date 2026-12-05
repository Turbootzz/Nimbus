package repository

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/db"
	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/lib/pq"
)

// personalPostgres runs every migration, upstream's and the 9xxxxx ones of
// this fork, on a real PostgreSQL and seeds one user with a board and two
// services. The SQLite tests can't check uuid columns, parameter types or
// the migrations themselves.
//
// It only runs when NIMBUS_TEST_PERSONAL_DSN points at a throwaway
// database, which it migrates and writes to. The personal workflow sets it.
func personalPostgres(t *testing.T) (database *sql.DB, userID string, serviceIDs []string) {
	t.Helper()
	dsn := os.Getenv("NIMBUS_TEST_PERSONAL_DSN")
	if dsn == "" {
		t.Skip("NIMBUS_TEST_PERSONAL_DSN is not set")
	}
	database, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	// The migration runner reads its files relative to the backend directory
	t.Chdir("../..")
	require.NoError(t, db.RunMigrations(database))
	// A second run applies nothing and must not fail
	require.NoError(t, db.RunMigrations(database))

	email := "personal-" + time.Now().Format("150405.000000000") + "@example.com"
	require.NoError(t, database.QueryRow(
		`INSERT INTO users (email, name, password, role) VALUES ($1, 'Personal', 'x', 'admin') RETURNING id`, email).Scan(&userID))
	t.Cleanup(func() { _, _ = database.Exec(`DELETE FROM users WHERE id = $1`, userID) })
	var boardID string
	require.NoError(t, database.QueryRow(
		`INSERT INTO boards (user_id, name, slug, is_default) VALUES ($1, 'Home', 'home', TRUE) RETURNING id`, userID).Scan(&boardID))
	for _, name := range []string{"Plex", "NAS"} {
		var id string
		require.NoError(t, database.QueryRow(
			`INSERT INTO services (user_id, board_id, name, url) VALUES ($1, $2, $3, 'http://example.lan') RETURNING id`,
			userID, boardID, name).Scan(&id))
		serviceIDs = append(serviceIDs, id)
	}
	return database, userID, serviceIDs
}

func TestPersonalPostgres_ServiceChecks(t *testing.T) {
	database, userID, services := personalPostgres(t)
	repo := NewServiceCheckRepository(database)
	ctx := context.Background()

	check, err := repo.Get(ctx, services[0])
	require.NoError(t, err)
	assert.Nil(t, check)

	now := time.Now().UTC().Truncate(time.Second)
	certEnd := now.Add(90 * 24 * time.Hour)
	require.NoError(t, repo.MarkChecked(ctx, services[0], now, &certEnd))
	require.NoError(t, repo.SaveSettings(ctx, services[0], models.ServiceCheckRequest{CheckType: "http", AcceptedCodes: "200-399,401", IntervalSeconds: 1800}))
	check, err = repo.Get(ctx, services[0])
	require.NoError(t, err)
	require.NotNil(t, check)
	assert.Equal(t, "200-399,401", check.AcceptedCodes)
	assert.Equal(t, 1800, check.IntervalSeconds)
	assert.True(t, check.LastCheckedAt.Equal(now))
	assert.True(t, check.CertExpiresAt.Equal(certEnd))

	until := now.Add(30 * time.Minute)
	count, err := repo.SetMaintenanceForUser(ctx, userID, &until)
	require.NoError(t, err)
	assert.Equal(t, int64(2), count)
	list, err := repo.ListByUserID(ctx, userID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, c := range list {
		assert.True(t, c.MaintenanceUntil.Equal(until))
	}
	count, err = repo.SetMaintenanceForUser(ctx, userID, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(2), count)
	require.NoError(t, repo.SetMaintenance(ctx, services[1], &until))
	require.NoError(t, repo.SetMaintenance(ctx, services[1], nil))

	// The database refuses what the handler refuses
	assert.Error(t, repo.SaveSettings(ctx, services[1], models.ServiceCheckRequest{CheckType: "icmp"}))

	// Deleting the service takes its row along
	_, err = database.Exec(`DELETE FROM services WHERE id = $1`, services[0])
	require.NoError(t, err)
	check, err = repo.Get(ctx, services[0])
	require.NoError(t, err)
	assert.Nil(t, check)
}
