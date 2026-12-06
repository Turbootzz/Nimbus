package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServiceTagRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewServiceTagRepository(db)
	ctx := context.Background()

	tags, err := repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, tags)

	require.NoError(t, repo.Set(ctx, "s-1", []string{"ia", "seguridad"}))
	require.NoError(t, repo.Set(ctx, "s-2", []string{"ia"}))
	require.NoError(t, repo.Set(ctx, "s-3", []string{"other-user"}))
	tags, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"s-1": {"ia", "seguridad"}, "s-2": {"ia"}}, tags)

	// Set replaces; an empty list clears
	require.NoError(t, repo.Set(ctx, "s-1", []string{"osint"}))
	require.NoError(t, repo.Set(ctx, "s-2", nil))
	tags, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"s-1": {"osint"}}, tags)

	// A duplicate fails as a whole and keeps what was there
	assert.Error(t, repo.Set(ctx, "s-1", []string{"a", "a"}))
	tags, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"s-1": {"osint"}}, tags)
}

func TestGroupParentRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewGroupParentRepository(db)
	ctx := context.Background()

	require.NoError(t, repo.Set(ctx, "g-2", "g-1"))
	parents, err := repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"g-2": "g-1"}, parents)
	other, err := repo.ListByUserID(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, other)

	// The database refuses a group under itself
	assert.Error(t, repo.Set(ctx, "g-1", "g-1"))

	// Top-level again
	require.NoError(t, repo.Set(ctx, "g-2", ""))
	parents, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, parents)

	// Deleting the parent leaves the child, without a parent
	require.NoError(t, repo.Set(ctx, "g-2", "g-1"))
	_, err = db.Exec(`DELETE FROM groups WHERE id = 'g-1'`)
	require.NoError(t, err)
	parents, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, parents)
	var groups int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM groups WHERE id = 'g-2'`).Scan(&groups))
	assert.Equal(t, 1, groups)
}

func TestServiceReleaseRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewServiceReleaseRepository(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	release, err := repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Nil(t, release)

	require.NoError(t, repo.SetRepo(ctx, "s-1", "Kareadita/Kavita"))
	require.NoError(t, repo.SetRepo(ctx, "s-2", "caddyserver/caddy"))
	due, err := repo.ListDue(ctx, now, 10)
	require.NoError(t, err)
	assert.Len(t, due, 2, "never checked: due")

	// The first version seen is also the acknowledged one: no update yet
	require.NoError(t, repo.SaveCheck(ctx, "s-1", "v0.8.0", "https://github.com/Kareadita/Kavita/releases/tag/v0.8.0", "", now))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "v0.8.0", release.LatestVersion)
	assert.Equal(t, "v0.8.0", release.SeenVersion)
	assert.False(t, release.UpdateAvailable)
	assert.True(t, release.CheckedAt.Equal(now))

	// A later release is news until it is acknowledged
	require.NoError(t, repo.SaveCheck(ctx, "s-1", "v0.9.0", "https://example.com/v0.9.0", "", now.Add(time.Hour)))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "v0.9.0", release.LatestVersion)
	assert.Equal(t, "v0.8.0", release.SeenVersion)
	assert.True(t, release.UpdateAvailable)

	// A failed look keeps the versions
	require.NoError(t, repo.SaveCheck(ctx, "s-1", "", "", "GitHub answered with status 500", now.Add(2*time.Hour)))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "v0.9.0", release.LatestVersion)
	assert.Equal(t, "GitHub answered with status 500", release.LastError)
	assert.True(t, release.UpdateAvailable)

	require.NoError(t, repo.MarkSeen(ctx, "s-1"))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.False(t, release.UpdateAvailable)

	// Only what was not looked at recently is due, the never checked first
	due, err = repo.ListDue(ctx, now.Add(time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, due, 1)
	assert.Equal(t, "s-2", due[0].ServiceID)
	due, err = repo.ListDue(ctx, now.Add(3*time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.Equal(t, "s-2", due[0].ServiceID)
	due, err = repo.ListDue(ctx, now.Add(3*time.Hour), 1)
	require.NoError(t, err)
	assert.Len(t, due, 1)

	// The same repository again keeps what is known; another one starts over
	require.NoError(t, repo.SetRepo(ctx, "s-1", "Kareadita/Kavita"))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "v0.9.0", release.LatestVersion)
	require.NoError(t, repo.SetRepo(ctx, "s-1", "getwud/wud"))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Equal(t, "getwud/wud", release.Repo)
	assert.Empty(t, release.LatestVersion)
	assert.Empty(t, release.SeenVersion)
	assert.Empty(t, release.LastError)
	assert.Nil(t, release.CheckedAt)

	list, err := repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Len(t, list, 2)
	list, err = repo.ListByUserID(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, list)

	require.NoError(t, repo.SetRepo(ctx, "s-1", ""))
	release, err = repo.Get(ctx, "s-1")
	require.NoError(t, err)
	assert.Nil(t, release)
}

func TestRaindropLinkRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewRaindropLinkRepository(db)
	ctx := context.Background()

	service := "s-1"
	require.NoError(t, repo.Link(ctx, "user-1", 101, "https://example.com/a", &service))
	require.NoError(t, repo.Link(ctx, "user-1", 102, "https://example.com/b", nil))
	require.NoError(t, repo.Link(ctx, "user-2", 101, "https://example.com/a", nil))
	// Handled once is handled: a second link changes nothing
	require.NoError(t, repo.Link(ctx, "user-1", 102, "https://example.com/b", &service))

	handled, err := repo.Handled(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{101: true, 102: true}, handled)

	// Deleting the tile keeps the bookmark handled, so it is not added again
	_, err = db.Exec(`DELETE FROM services WHERE id = 's-1'`)
	require.NoError(t, err)
	handled, err = repo.Handled(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{101: true, 102: true}, handled)
	var linked int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM raindrop_links WHERE service_id IS NOT NULL`).Scan(&linked))
	assert.Zero(t, linked)

	integrations, err := repo.Integrations(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []RaindropIntegration{{ID: "i-1", UserID: "user-1"}, {ID: "i-3", UserID: "user-2"}}, integrations)
}

func TestGroupLayoutRepository(t *testing.T) {
	db := setupPersonalTestDB(t)
	repo := NewGroupLayoutRepository(db)
	ctx := context.Background()

	layouts, err := repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, layouts)

	require.NoError(t, repo.Set(ctx, "g-1", `{"v":1,"cols":6}`))
	require.NoError(t, repo.Set(ctx, "g-2", `{"v":1,"cols":8}`))
	// Saving again replaces
	require.NoError(t, repo.Set(ctx, "g-1", `{"v":1,"cols":12}`))
	layouts, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"g-1": `{"v":1,"cols":12}`, "g-2": `{"v":1,"cols":8}`}, layouts)
	other, err := repo.ListByUserID(ctx, "user-2")
	require.NoError(t, err)
	assert.Empty(t, other)

	// A group nobody has can't have a layout
	assert.Error(t, repo.Set(ctx, "g-missing", `{}`))

	require.NoError(t, repo.Delete(ctx, "g-2"))
	require.NoError(t, repo.Delete(ctx, "g-2"), "deleting what is not there is fine")
	// Deleting the group deletes its layout
	_, err = db.Exec(`DELETE FROM groups WHERE id = 'g-1'`)
	require.NoError(t, err)
	layouts, err = repo.ListByUserID(ctx, "user-1")
	require.NoError(t, err)
	assert.Empty(t, layouts)
}
