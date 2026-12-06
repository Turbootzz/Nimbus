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
	require.NoError(t, repo.MarkChecked(ctx, services[0], now, &certEnd, false))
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

// The other 9xxxxx tables, with the statements SQLite reads differently:
// upserts with CASE, parameters used twice, ORDER BY on a boolean
func TestPersonalPostgres_TagsParentsReleasesRaindrop(t *testing.T) {
	database, userID, services := personalPostgres(t)
	ctx := context.Background()

	tags := NewServiceTagRepository(database)
	require.NoError(t, tags.Set(ctx, services[0], []string{"ia", "seguridad"}))
	require.NoError(t, tags.Set(ctx, services[0], []string{"osint"}))
	byService, err := tags.ListByUserID(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{services[0]: {"osint"}}, byService)

	var boardID string
	require.NoError(t, database.QueryRow(`SELECT id FROM boards WHERE user_id = $1`, userID).Scan(&boardID))
	var groups []string
	for _, name := range []string{"Seguridad", "OSINT"} {
		var id string
		require.NoError(t, database.QueryRow(
			`INSERT INTO groups (user_id, board_id, name, position) VALUES ($1, $2, $3, 1) RETURNING id`, userID, boardID, name).Scan(&id))
		groups = append(groups, id)
	}
	parents := NewGroupParentRepository(database)
	require.NoError(t, parents.Set(ctx, groups[1], groups[0]))
	require.NoError(t, parents.Set(ctx, groups[1], groups[0]), "setting it again is fine")
	assert.Error(t, parents.Set(ctx, groups[0], groups[0]))
	byGroup, err := parents.ListByUserID(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{groups[1]: groups[0]}, byGroup)
	require.NoError(t, parents.Set(ctx, groups[1], ""))

	layouts := NewGroupLayoutRepository(database)
	require.NoError(t, layouts.Set(ctx, groups[0], `{"v":1,"cols":6}`))
	require.NoError(t, layouts.Set(ctx, groups[0], `{"v":1,"cols":12,"notes":[{"id":"n1","text":"año"}]}`))
	byTab, err := layouts.ListByUserID(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{groups[0]: `{"v":1,"cols":12,"notes":[{"id":"n1","text":"año"}]}`}, byTab)
	require.NoError(t, layouts.Delete(ctx, groups[0]))
	require.NoError(t, layouts.Set(ctx, groups[1], `{}`))
	_, err = database.Exec(`DELETE FROM groups WHERE id = $1`, groups[1])
	require.NoError(t, err)
	byTab, err = layouts.ListByUserID(ctx, userID)
	require.NoError(t, err)
	assert.Empty(t, byTab)

	releases := NewServiceReleaseRepository(database)
	now := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, releases.SetRepo(ctx, services[0], "Kareadita/Kavita"))
	require.NoError(t, releases.SetRepo(ctx, services[1], "caddyserver/caddy"))
	require.NoError(t, releases.SaveCheck(ctx, services[0], "v0.8.0", "https://example.com/v0.8.0", "", now))
	require.NoError(t, releases.SaveCheck(ctx, services[0], "v0.9.0", "https://example.com/v0.9.0", "", now))
	require.NoError(t, releases.SaveCheck(ctx, services[0], "", "", "failed", now))
	release, err := releases.Get(ctx, services[0])
	require.NoError(t, err)
	assert.Equal(t, "v0.9.0", release.LatestVersion)
	assert.Equal(t, "v0.8.0", release.SeenVersion)
	assert.True(t, release.UpdateAvailable)
	assert.Equal(t, "failed", release.LastError)
	due, err := releases.ListDue(ctx, now.Add(time.Hour), 10)
	require.NoError(t, err)
	var dueIDs []string
	for _, d := range due {
		if d.ServiceID == services[0] || d.ServiceID == services[1] {
			dueIDs = append(dueIDs, d.ServiceID)
		}
	}
	assert.Equal(t, []string{services[1], services[0]}, dueIDs, "the never checked first")
	require.NoError(t, releases.MarkSeen(ctx, services[0]))
	require.NoError(t, releases.SetRepo(ctx, services[0], "getwud/wud"))
	release, err = releases.Get(ctx, services[0])
	require.NoError(t, err)
	assert.Empty(t, release.LatestVersion)
	assert.Nil(t, release.CheckedAt)
	list, err := releases.ListByUserID(ctx, userID)
	require.NoError(t, err)
	assert.Len(t, list, 2)
	require.NoError(t, releases.SetRepo(ctx, services[0], ""))

	links := NewRaindropLinkRepository(database)
	require.NoError(t, links.Link(ctx, userID, 9000000001, "https://example.com/a", &services[1]))
	require.NoError(t, links.Link(ctx, userID, 9000000002, "https://example.com/b", nil))
	require.NoError(t, links.Link(ctx, userID, 9000000002, "https://example.com/b", &services[1]))
	_, err = database.Exec(`DELETE FROM services WHERE id = $1`, services[1])
	require.NoError(t, err)
	handled, err := links.Handled(ctx, userID)
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{9000000001: true, 9000000002: true}, handled)
	_, err = links.Integrations(ctx)
	require.NoError(t, err)
}

// Migration 900006 widens the check on groups.tile_style: every style the
// models accept can be stored, and a name nobody knows still can't.
func TestPersonalPostgres_TileStyles(t *testing.T) {
	database, userID, _ := personalPostgres(t)

	var boardID string
	require.NoError(t, database.QueryRow(`SELECT id FROM boards WHERE user_id = $1`, userID).Scan(&boardID))
	insert := func(style string) error {
		_, err := database.Exec(`
			INSERT INTO groups (user_id, board_id, name, color, position, is_default, monitoring_enabled, tile_style, created_at, updated_at)
			VALUES ($1, $2, $3, '#0ea5e9', 0, FALSE, TRUE, $4, NOW(), NOW())`,
			userID, boardID, "Estilo "+style, style)
		return err
	}

	for _, style := range append([]string{models.TileStyleCards, models.TileStyleChips}, models.PersonalTileStyles...) {
		assert.True(t, models.IsValidTileStyle(style), style)
		assert.NoError(t, insert(style), style)
	}
	assert.False(t, models.IsValidTileStyle("mosaic"))
	assert.Error(t, insert("mosaic"), "the check still refuses a style nobody knows")

	// One check on the column, under upstream's name
	var checks int
	require.NoError(t, database.QueryRow(`
		SELECT COUNT(*) FROM pg_constraint
		WHERE conrelid = 'groups'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%tile_style%'`).Scan(&checks))
	assert.Equal(t, 1, checks)
	var name string
	require.NoError(t, database.QueryRow(`
		SELECT conname FROM pg_constraint
		WHERE conrelid = 'groups'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%tile_style%'`).Scan(&name))
	assert.Equal(t, "groups_tile_style_check", name)
}
