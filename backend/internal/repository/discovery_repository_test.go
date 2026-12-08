package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupDiscoveryTestDB has two admins and a user, with Docker integrations
// of both kinds of owner
func setupDiscoveryTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	admin1, admin2, user := seedUser(t, db, "user-1"), seedUser(t, db, "user-2"), seedUser(t, db, "user-3")
	_, err := db.Exec(`UPDATE users SET role = 'admin' WHERE id IN ($1, $2)`, admin1, admin2)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO integrations (id, user_id, kind, name, base_url) VALUES
		($1, $5, 'docker', 'B', 'http://a.lan:2375'),
		($2, $5, 'docker', 'A', 'http://b.lan:2375'),
		($3, $5, 'sonarr', 'Sonarr', 'http://sonarr.lan'),
		($4, $6, 'docker', 'Not an admin', 'http://c.lan:2375')`,
		testutil.ID("i-1"), testutil.ID("i-2"), testutil.ID("i-3"), testutil.ID("i-4"), admin1, user)
	require.NoError(t, err)
	return db
}

func TestDiscoveryRepository_ClaimLinkRelease(t *testing.T) {
	db := setupDiscoveryTestDB(t)
	repo := NewDiscoveryRepository(db)
	ctx := context.Background()
	now := time.Now()
	service := &models.Service{UserID: testutil.ID("user-1"), Name: "Web", URL: "http://web.lan", Status: models.StatusUnknown, IconType: models.IconTypeEmoji, CardSize: models.CardSize2x1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, NewServiceRepository(db).Create(ctx, service))

	claimed, err := repo.Claim(ctx, testutil.ID("user-1"), "i-1/web", true)
	require.NoError(t, err)
	assert.True(t, claimed)
	claimed, err = repo.Claim(ctx, testutil.ID("user-1"), "i-1/web", true)
	require.NoError(t, err)
	assert.False(t, claimed, "only the first claim wins")
	claimed, err = repo.Claim(ctx, testutil.ID("user-2"), "i-1/web", false)
	require.NoError(t, err)
	assert.True(t, claimed, "claims are per user")

	require.NoError(t, repo.SetService(ctx, testutil.ID("user-1"), "i-1/web", service.ID))
	handled, err := repo.List(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	require.Len(t, handled, 1)
	require.NotNil(t, handled["i-1/web"])
	assert.Equal(t, service.ID, *handled["i-1/web"])

	// A container that became a service can't be released
	require.NoError(t, repo.Release(ctx, testutil.ID("user-1"), "i-1/web"))
	handled, err = repo.List(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Len(t, handled, 1)

	// Deleting the service leaves the container ignored, which can be released
	_, err = db.Exec(`DELETE FROM services WHERE id = $1`, service.ID)
	require.NoError(t, err)
	handled, err = repo.List(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	serviceID, isHandled := handled["i-1/web"]
	assert.True(t, isHandled)
	assert.Nil(t, serviceID)

	require.NoError(t, repo.Release(ctx, testutil.ID("user-1"), "i-1/web"))
	handled, err = repo.List(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Empty(t, handled)
	handled, err = repo.List(ctx, testutil.ID("user-2"))
	require.NoError(t, err)
	assert.Len(t, handled, 1, "another user's rows are untouched")
}

func TestDiscoveryRepository_AdminIntegrations(t *testing.T) {
	repo := NewDiscoveryRepository(setupDiscoveryTestDB(t))

	list, err := repo.AdminIntegrations(context.Background(), "docker")
	require.NoError(t, err)
	require.Len(t, list, 2, "only Docker integrations of current admins")
	assert.Equal(t, []string{testutil.ID("i-2"), testutil.ID("i-1")}, []string{list[0].ID, list[1].ID}, "by name")
	assert.Equal(t, testutil.ID("user-1"), list[0].UserID)
}

func TestDiscoveryRepository_ReleaseLeavesAPendingClaim(t *testing.T) {
	db := setupDiscoveryTestDB(t)
	repo := NewDiscoveryRepository(db)
	ctx := context.Background()
	count := func() int {
		handled, err := repo.List(ctx, testutil.ID("user-1"))
		require.NoError(t, err)
		return len(handled)
	}

	_, err := repo.Claim(ctx, testutil.ID("user-1"), "i-1/web", true)
	require.NoError(t, err)
	require.NoError(t, repo.Release(ctx, testutil.ID("user-1"), "i-1/web"))
	assert.Equal(t, 1, count(), "un-ignoring leaves an add in progress alone")

	// An add that died between Claim and SetService does not hide the container forever
	_, err = db.Exec(`UPDATE discovered_containers SET created_at = '2000-01-01 00:00:00'`)
	require.NoError(t, err)
	require.NoError(t, repo.Release(ctx, testutil.ID("user-1"), "i-1/web"))
	assert.Zero(t, count())

	// A failed add gives its claim back; Unclaim leaves an ignored container ignored
	_, err = repo.Claim(ctx, testutil.ID("user-1"), "i-1/web", true)
	require.NoError(t, err)
	require.NoError(t, repo.Unclaim(ctx, testutil.ID("user-1"), "i-1/web"))
	assert.Zero(t, count())
	_, err = repo.Claim(ctx, testutil.ID("user-1"), "i-1/web", false)
	require.NoError(t, err)
	require.NoError(t, repo.Unclaim(ctx, testutil.ID("user-1"), "i-1/web"))
	assert.Equal(t, 1, count())
}
