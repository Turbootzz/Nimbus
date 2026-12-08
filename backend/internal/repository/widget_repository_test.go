package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupWidgetTestDB has two users, user-1 and user-2
func setupWidgetTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	seedUser(t, db, "user-1")
	seedUser(t, db, "user-2")
	return db
}

// addService gives the user a service at a position, on their default board
func addService(t *testing.T, db *sql.DB, name, userID string, position int) string {
	t.Helper()
	board, err := NewBoardRepository(db).EnsureDefault(context.Background(), userID)
	require.NoError(t, err)
	id := testutil.ID(name)
	_, err = db.Exec(`INSERT INTO services (id, user_id, name, url, position, board_id) VALUES ($1, $2, $3, $4, $5, $6)`,
		id, userID, name, "http://"+name+".lan", position, board.ID)
	require.NoError(t, err)
	return id
}

func newTestWidget(userID, typ string) *models.Widget {
	return &models.Widget{
		UserID:         userID,
		Type:           typ,
		Title:          "My " + typ,
		Config:         json.RawMessage(`{"content":"hi"}`),
		CardSize:       models.CardSize2x2,
		RefreshSeconds: 300,
		Enabled:        true,
	}
}

func servicePosition(t *testing.T, db *sql.DB, id string) int {
	t.Helper()
	var pos int
	require.NoError(t, db.QueryRow(`SELECT position FROM services WHERE id = $1`, id).Scan(&pos))
	return pos
}

func TestWidgetRepository_CreateAppendsAfterServices(t *testing.T) {
	db := setupWidgetTestDB(t)
	repo := NewWidgetRepository(db)
	ctx := context.Background()

	addService(t, db, "s1", testutil.ID("user-1"), 0)
	addService(t, db, "s2", testutil.ID("user-1"), 4)
	addService(t, db, "s3", testutil.ID("user-2"), 9)

	first := newTestWidget(testutil.ID("user-1"), "markdown")
	require.NoError(t, repo.Create(ctx, first, 10))
	assert.NotEmpty(t, first.ID)
	assert.Equal(t, 5, first.Position, "after the user's last service, ignoring other users")
	assert.False(t, first.CreatedAt.IsZero())

	second := newTestWidget(testutil.ID("user-1"), "clock")
	require.NoError(t, repo.Create(ctx, second, 10))
	assert.Equal(t, 6, second.Position, "after the last widget")

	other := newTestWidget(testutil.ID("user-2"), "clock")
	require.NoError(t, repo.Create(ctx, other, 10))
	assert.Equal(t, 10, other.Position)

	fresh := newTestWidget(testutil.ID("user-1"), "clock")
	_, err := db.Exec(`DELETE FROM services; DELETE FROM widgets`)
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, fresh, 10))
	assert.Equal(t, 0, fresh.Position, "an empty grid starts at 0")
}

func TestWidgetRepository_CreateLimit(t *testing.T) {
	repo := NewWidgetRepository(setupWidgetTestDB(t))
	ctx := context.Background()

	for range 2 {
		require.NoError(t, repo.Create(ctx, newTestWidget(testutil.ID("user-1"), "clock"), 2))
	}
	err := repo.Create(ctx, newTestWidget(testutil.ID("user-1"), "clock"), 2)
	assert.ErrorIs(t, err, ErrWidgetLimitReached)

	require.NoError(t, repo.Create(ctx, newTestWidget(testutil.ID("user-2"), "clock"), 2), "limit is per user")
}

func TestWidgetRepository_GetListScopedToOwner(t *testing.T) {
	db := setupWidgetTestDB(t)
	repo := NewWidgetRepository(db)
	ctx := context.Background()

	group := &models.Group{UserID: testutil.ID("user-1"), Name: "Media", Color: models.DefaultGroupColor, MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, NewGroupRepository(db).Create(ctx, group))
	groupID := group.ID
	a := newTestWidget(testutil.ID("user-1"), "markdown")
	a.GroupID = &groupID
	require.NoError(t, repo.Create(ctx, a, 10))
	b := newTestWidget(testutil.ID("user-1"), "clock")
	require.NoError(t, repo.Create(ctx, b, 10))
	require.NoError(t, repo.Create(ctx, newTestWidget(testutil.ID("user-2"), "clock"), 10))

	got, err := repo.GetByID(ctx, a.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, "markdown", got.Type)
	assert.Equal(t, "My markdown", got.Title)
	assert.Equal(t, &groupID, got.GroupID)
	assert.Nil(t, got.IntegrationID)
	assert.JSONEq(t, `{"content":"hi"}`, string(got.Config))
	assert.Equal(t, models.CardSize2x2, got.CardSize)
	assert.True(t, got.Enabled)

	_, err = repo.GetByID(ctx, a.ID, testutil.ID("user-2"))
	assert.ErrorIs(t, err, ErrWidgetNotFound)

	list, err := repo.ListByUserID(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	if assert.Len(t, list, 2) {
		assert.Equal(t, a.ID, list[0].ID, "sorted by position")
		assert.Equal(t, b.ID, list[1].ID)
	}

	empty, err := repo.ListByUserID(ctx, testutil.ID("nobody"))
	require.NoError(t, err)
	assert.NotNil(t, empty, "empty list must encode as [] not null")
}

func TestWidgetRepository_Update(t *testing.T) {
	repo := NewWidgetRepository(setupWidgetTestDB(t))
	ctx := context.Background()

	w := newTestWidget(testutil.ID("user-1"), "markdown")
	require.NoError(t, repo.Create(ctx, w, 10))

	w.Title = "Renamed"
	w.Config = json.RawMessage(`{"content":"new"}`)
	w.CardSize = models.CardSize1x1
	w.Enabled = false
	w.Type = "clock" // ignored: type never changes
	require.NoError(t, repo.Update(ctx, w))

	got, err := repo.GetByID(ctx, w.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, "markdown", got.Type)
	assert.Equal(t, "Renamed", got.Title)
	assert.JSONEq(t, `{"content":"new"}`, string(got.Config))
	assert.Equal(t, models.CardSize1x1, got.CardSize)
	assert.False(t, got.Enabled)

	w.UserID = testutil.ID("user-2")
	assert.ErrorIs(t, repo.Update(ctx, w), ErrWidgetNotFound, "can't update another user's widget")
}

func TestWidgetRepository_Delete(t *testing.T) {
	repo := NewWidgetRepository(setupWidgetTestDB(t))
	ctx := context.Background()

	w := newTestWidget(testutil.ID("user-1"), "clock")
	require.NoError(t, repo.Create(ctx, w, 10))

	assert.ErrorIs(t, repo.Delete(ctx, w.ID, testutil.ID("user-2")), ErrWidgetNotFound)
	require.NoError(t, repo.Delete(ctx, w.ID, testutil.ID("user-1")))
	assert.ErrorIs(t, repo.Delete(ctx, w.ID, testutil.ID("user-1")), ErrWidgetNotFound)
}

func TestWidgetRepository_ReorderTiles(t *testing.T) {
	db := setupWidgetTestDB(t)
	repo := NewWidgetRepository(db)
	ctx := context.Background()

	s1, s2 := addService(t, db, "s1", testutil.ID("user-1"), 0), addService(t, db, "s2", testutil.ID("user-2"), 0)
	w := newTestWidget(testutil.ID("user-1"), "clock")
	require.NoError(t, repo.Create(ctx, w, 10))
	assert.Equal(t, 1, w.Position)

	// Widget first, service second
	err := repo.ReorderTiles(ctx, testutil.ID("user-1"), []models.TilePosition{
		{ID: w.ID, Kind: models.TileKindWidget, Position: 0},
		{ID: s1, Kind: models.TileKindService, Position: 1},
	})
	require.NoError(t, err)

	got, err := repo.GetByID(ctx, w.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, 0, got.Position)
	assert.Equal(t, 1, servicePosition(t, db, s1))

	// Another user's service rolls back the whole batch
	err = repo.ReorderTiles(ctx, testutil.ID("user-1"), []models.TilePosition{
		{ID: w.ID, Kind: models.TileKindWidget, Position: 7},
		{ID: s2, Kind: models.TileKindService, Position: 8},
	})
	assert.True(t, errors.Is(err, ErrTileNotFound))
	got, err = repo.GetByID(ctx, w.ID, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, 0, got.Position, "nothing changes when one tile fails")
	assert.Equal(t, 0, servicePosition(t, db, s2))

	// A widget ID sent as a service is not found either
	err = repo.ReorderTiles(ctx, testutil.ID("user-1"), []models.TilePosition{{ID: w.ID, Kind: models.TileKindService, Position: 3}})
	assert.ErrorIs(t, err, ErrTileNotFound)

	err = repo.ReorderTiles(ctx, testutil.ID("user-1"), []models.TilePosition{{ID: w.ID, Kind: "group", Position: 3}})
	assert.Error(t, err)
}

func TestWidgetRepository_CreateCompactsHugePositions(t *testing.T) {
	db := setupWidgetTestDB(t)
	repo := NewWidgetRepository(db)
	ctx := context.Background()

	// Older reorders accepted any position
	s1, s2 := addService(t, db, "s1", testutil.ID("user-1"), 5), addService(t, db, "s2", testutil.ID("user-1"), 2147483647)

	w := newTestWidget(testutil.ID("user-1"), "clock")
	require.NoError(t, repo.Create(ctx, w, 10))
	assert.Equal(t, 2, w.Position, "tiles are renumbered, then the widget goes last")
	assert.Equal(t, 0, servicePosition(t, db, s1))
	assert.Equal(t, 1, servicePosition(t, db, s2))
}
