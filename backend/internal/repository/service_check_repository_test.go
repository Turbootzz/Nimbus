package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/mattn/go-sqlite3"
)

// personalTestSchema mirrors the 9xxxxx migrations for SQLite
const personalTestSchema = `
	CREATE TABLE users (id TEXT PRIMARY KEY);
	CREATE TABLE groups (id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE);
	CREATE TABLE services (id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE);
	CREATE TABLE service_checks (
		service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
		check_type TEXT NOT NULL DEFAULT 'http' CHECK (check_type IN ('http', 'tcp', 'dns')),
		check_target TEXT NOT NULL DEFAULT '',
		interval_seconds INTEGER NOT NULL DEFAULT 0 CHECK (interval_seconds >= 0),
		accepted_codes TEXT NOT NULL DEFAULT '',
		maintenance_until TIMESTAMP,
		cert_expires_at TIMESTAMP,
		last_checked_at TIMESTAMP
	);
	CREATE TABLE service_tags (
		service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
		tag TEXT NOT NULL,
		PRIMARY KEY (service_id, tag)
	);
	CREATE TABLE group_parents (
		group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
		parent_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
		CHECK (group_id <> parent_id)
	);
	CREATE TABLE group_layouts (
		group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
		layout TEXT NOT NULL,
		updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE service_releases (
		service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
		repo TEXT NOT NULL,
		latest_version TEXT NOT NULL DEFAULT '',
		latest_url TEXT NOT NULL DEFAULT '',
		seen_version TEXT NOT NULL DEFAULT '',
		checked_at TIMESTAMP,
		last_error TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE raindrop_links (
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		raindrop_id INTEGER NOT NULL,
		url TEXT NOT NULL DEFAULT '',
		service_id TEXT REFERENCES services(id) ON DELETE SET NULL,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (user_id, raindrop_id)
	);
	CREATE TABLE integrations (id TEXT PRIMARY KEY, user_id TEXT NOT NULL, kind TEXT NOT NULL);
	INSERT INTO users (id) VALUES ('user-1'), ('user-2');
	INSERT INTO groups (id, user_id) VALUES ('g-1', 'user-1'), ('g-2', 'user-1'), ('g-3', 'user-2');
	INSERT INTO integrations (id, user_id, kind) VALUES ('i-1', 'user-1', 'raindrop'), ('i-2', 'user-1', 'sonarr'), ('i-3', 'user-2', 'raindrop');
	INSERT INTO services (id, user_id) VALUES ('s-1', 'user-1'), ('s-2', 'user-1'), ('s-3', 'user-2');
`

func setupPersonalTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", "file::memory:?_foreign_keys=on")
	require.NoError(t, err)
	db.SetMaxOpenConns(1) // every connection to :memory: is its own database
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(personalTestSchema)
	require.NoError(t, err)
	return db
}

func TestServiceCheckRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewServiceCheckRepository(db)
	ctx := context.Background()

	check, err := repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Nil(t, check, "no row: the defaults")

	// A check creates the row
	checkedAt := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	certEnd := checkedAt.Add(60 * 24 * time.Hour)
	require.NoError(t, repo.MarkChecked(ctx, "s-1", checkedAt, &certEnd, false))
	check, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	require.NotNil(t, check)
	assert.Equal(t, "http", check.CheckType)
	assert.True(t, check.LastCheckedAt.Equal(checkedAt))
	assert.True(t, check.CertExpiresAt.Equal(certEnd))
	assert.Nil(t, check.MaintenanceUntil)

	// Settings keep what the checks recorded, and the other way round
	require.NoError(t, repo.SaveSettings(ctx, "s-1", models.ServiceCheckRequest{CheckType: "tcp", CheckTarget: "nas.lan:22", IntervalSeconds: 600}))
	later := checkedAt.Add(time.Hour)
	// A failed check that saw no certificate keeps the recorded one
	require.NoError(t, repo.MarkChecked(ctx, "s-1", checkedAt.Add(time.Minute), nil, true))
	check, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.True(t, check.LastCheckedAt.Equal(checkedAt.Add(time.Minute)))
	require.NotNil(t, check.CertExpiresAt)
	assert.True(t, check.CertExpiresAt.Equal(certEnd))

	require.NoError(t, repo.MarkChecked(ctx, "s-1", later, nil, false))
	check, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "tcp", check.CheckType)
	assert.Equal(t, "nas.lan:22", check.CheckTarget)
	assert.Equal(t, 600, check.IntervalSeconds)
	assert.True(t, check.LastCheckedAt.Equal(later))
	assert.Nil(t, check.CertExpiresAt, "a check that worked without a certificate clears the old one")

	// Maintenance of one service
	until := checkedAt.Add(2 * time.Hour)
	require.NoError(t, repo.SetMaintenance(ctx, "s-2", &until))
	check, err = repo.Get(ctx, "s-2")
	require.NoError(t, err)
	assert.True(t, check.MaintenanceUntil.Equal(until))
	require.NoError(t, repo.SetMaintenance(ctx, "s-2", nil))
	check, err = repo.Get(ctx, "s-2")
	require.NoError(t, err)
	assert.Nil(t, check.MaintenanceUntil)

	// Maintenance of everything a user has, with and without a row
	count, err := repo.SetMaintenanceForUser(ctx, "user-1", &until)
	require.NoError(t, err)
	assert.Equal(t, int64(2), count)
	list, err := repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, c := range list {
		assert.True(t, c.MaintenanceUntil.Equal(until), c.ServiceID)
	}
	check, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "tcp", check.CheckType, "maintenance leaves the settings alone")

	// Another user's services are not touched or listed
	other, err := repo.ListByUserID(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, other)

	// The row goes with the service
	_, err = db.Exec(`DELETE FROM services WHERE id = 's-1'`)
	require.NoError(t, err)
	check, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Nil(t, check)

	// A constraint the handler also checks
	assert.Error(t, repo.SaveSettings(ctx, "s-2", models.ServiceCheckRequest{CheckType: "icmp"}))
	assert.Error(t, repo.MarkChecked(ctx, "missing", checkedAt, nil, false), "no such service")
}
