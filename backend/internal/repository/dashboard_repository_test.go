package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testDashboardLimits = DashboardLimits{Integrations: 2, Widgets: 2}

// setupDashboardTestDB has two users, user-1 and user-2
func setupDashboardTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	seedUser(t, db, "user-1")
	seedUser(t, db, "user-2")
	return db
}

// testDashboardRows is a small dashboard: a default group with a service and
// a widget in it, a second group, and an integration the service uses
func testDashboardRows(prefix string) *DashboardRows {
	now := time.Now()
	defaultGroup, integration := testutil.ID(prefix+"-default"), testutil.ID(prefix+"-integration")
	return &DashboardRows{
		Groups: []*models.Group{
			{ID: defaultGroup, Name: "Main", Color: "#0ea5e9", IsDefault: true, MonitoringEnabled: true, TileStyle: models.TileStyleCards, CreatedAt: now, UpdatedAt: now},
			{ID: testutil.ID(prefix + "-tools"), Name: "Tools", Color: "#0ea5e9", MonitoringEnabled: true, TileStyle: models.TileStyleChips, CreatedAt: now, UpdatedAt: now},
		},
		Integrations: []*models.Integration{
			{ID: integration, Kind: "sonarr", Name: "Sonarr", BaseURL: "http://sonarr.lan", AuthType: models.IntegrationAuthAPIKey, VerifyTLS: true, RefreshSeconds: 60},
		},
		Services: []*models.Service{{
			ID: testutil.ID(prefix + "-service"), Name: "Sonarr", URL: "http://sonarr.lan", Icon: "📺", IconType: models.IconTypeImageUpload,
			IconImagePath: prefix + ".png", Status: models.StatusUnknown, Position: 0, CardSize: models.CardSize2x1,
			GroupID: &defaultGroup, IntegrationID: &integration, MonitoringEnabled: true, CreatedAt: now, UpdatedAt: now,
		}},
		Widgets: []*models.Widget{{
			ID: testutil.ID(prefix + "-widget"), Type: "markdown", Title: "Note", GroupID: &defaultGroup, Config: json.RawMessage(`{"content":"hi"}`),
			CardSize: models.CardSize2x2, Position: 1, RefreshSeconds: 300, Enabled: true,
		}},
	}
}

func TestDashboardApplyReplaceOnlyWipesTheUser(t *testing.T) {
	db := setupDashboardTestDB(t)
	repo := NewDashboardRepository(db)
	ctx := context.Background()
	_, err := repo.Apply(ctx, testutil.ID("user-1"), true, testDashboardRows("old"), testDashboardLimits)
	require.NoError(t, err)
	_, err = repo.Apply(ctx, testutil.ID("user-2"), true, testDashboardRows("other"), testDashboardLimits)
	require.NoError(t, err)

	rows := testDashboardRows("new")
	rows.Preferences = &models.PreferencesUpdateRequest{ThemeMode: stringPtr("dark")}
	applied, err := repo.Apply(ctx, testutil.ID("user-1"), true, rows, testDashboardLimits)
	require.NoError(t, err)

	assert.Equal(t, DashboardState{Groups: 2, Services: 1, Widgets: 1, Integrations: 1, DefaultGroupID: testutil.ID("old-default")}, applied.Before)
	assert.Equal(t, []string{"old.png"}, applied.RemovedIcons)

	state, err := repo.State(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, DashboardState{Groups: 2, Services: 1, Widgets: 1, Integrations: 1, DefaultGroupID: testutil.ID("new-default")}, state)
	other, err := repo.State(ctx, testutil.ID("user-2"))
	require.NoError(t, err)
	assert.Equal(t, DashboardState{Groups: 2, Services: 1, Widgets: 1, Integrations: 1, DefaultGroupID: testutil.ID("other-default")}, other)

	var themeMode string
	require.NoError(t, db.QueryRow(`SELECT theme_mode FROM user_preferences WHERE user_id = $1`, testutil.ID("user-1")).Scan(&themeMode))
	assert.Equal(t, "dark", themeMode)

	// Imported integrations never have credentials
	integration, err := NewIntegrationRepository(db).GetByID(ctx, testutil.ID("new-integration"), testutil.ID("user-1"))
	require.NoError(t, err)
	assert.False(t, integration.HasCredentials)
	assert.Equal(t, models.IntegrationAuthAPIKey, integration.AuthType)
}

// A file another user's service points at must survive the replace
func TestDashboardApplyReplaceKeepsIconsStillInUse(t *testing.T) {
	db := setupDashboardTestDB(t)
	repo := NewDashboardRepository(db)
	ctx := context.Background()
	_, err := repo.Apply(ctx, testutil.ID("user-1"), true, testDashboardRows("old"), testDashboardLimits)
	require.NoError(t, err)
	shared := testDashboardRows("other")
	shared.Services[0].IconImagePath = "old.png"
	_, err = repo.Apply(ctx, testutil.ID("user-2"), true, shared, testDashboardLimits)
	require.NoError(t, err)

	applied, err := repo.Apply(ctx, testutil.ID("user-1"), true, testDashboardRows("new"), testDashboardLimits)
	require.NoError(t, err)
	assert.Empty(t, applied.RemovedIcons)
}

func TestDashboardApplyMergeOffsetsPositionsAndReusesTheDefaultGroup(t *testing.T) {
	db := setupDashboardTestDB(t)
	repo := NewDashboardRepository(db)
	ctx := context.Background()
	limits := DashboardLimits{Integrations: 10, Widgets: 10}
	_, err := repo.Apply(ctx, testutil.ID("user-1"), false, testDashboardRows("first"), limits)
	require.NoError(t, err)

	rows := testDashboardRows("second")
	applied, err := repo.Apply(ctx, testutil.ID("user-1"), false, rows, limits)
	require.NoError(t, err)

	assert.Empty(t, applied.RemovedIcons)
	assert.Equal(t, testutil.ID("first-default"), applied.Before.DefaultGroupID)
	// The second default group was not created; its tiles joined the first
	require.Len(t, rows.Groups, 1)
	assert.Equal(t, testutil.ID("first-default"), *rows.Services[0].GroupID)
	assert.Equal(t, testutil.ID("first-default"), *rows.Widgets[0].GroupID)

	var groupPositions, tilePositions []int
	scanInts(t, db, &groupPositions, `SELECT position FROM groups WHERE user_id = $1 ORDER BY position`, testutil.ID("user-1"))
	assert.Equal(t, []int{0, 1, 2}, groupPositions)
	scanInts(t, db, &tilePositions, `SELECT position FROM (
		SELECT position FROM services WHERE user_id = $1 UNION ALL SELECT position FROM widgets WHERE user_id = $1
	) AS tiles ORDER BY position`, testutil.ID("user-1"))
	assert.Equal(t, []int{0, 1, 2, 3}, tilePositions)
}

func TestDashboardApplyRollsBackWhenALimitIsHit(t *testing.T) {
	db := setupDashboardTestDB(t)
	repo := NewDashboardRepository(db)
	ctx := context.Background()
	_, err := repo.Apply(ctx, testutil.ID("user-1"), true, testDashboardRows("old"), testDashboardLimits)
	require.NoError(t, err)

	tooMany := testDashboardRows("new")
	for _, id := range []string{testutil.ID("w2"), testutil.ID("w3")} {
		tooMany.Widgets = append(tooMany.Widgets, &models.Widget{ID: id, Type: "markdown", Config: json.RawMessage(`{}`), CardSize: models.CardSize2x1, RefreshSeconds: 300})
	}
	_, err = repo.Apply(ctx, testutil.ID("user-1"), true, tooMany, testDashboardLimits)
	assert.ErrorIs(t, err, ErrWidgetLimitReached)

	// The wipe of the replace was rolled back with it
	state, err := repo.State(ctx, testutil.ID("user-1"))
	require.NoError(t, err)
	assert.Equal(t, testutil.ID("old-default"), state.DefaultGroupID)
	assert.Equal(t, 1, state.Services)

	// A merge counts what the user keeps
	_, err = repo.Apply(ctx, testutil.ID("user-1"), false, testDashboardRows("more"), DashboardLimits{Integrations: 1, Widgets: 10})
	assert.ErrorIs(t, err, ErrIntegrationLimitReached)
}

func scanInts(t *testing.T, db *sql.DB, out *[]int, query string, args ...any) {
	t.Helper()
	rows, err := db.Query(query, args...)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var n int
		require.NoError(t, rows.Scan(&n))
		*out = append(*out, n)
	}
	require.NoError(t, rows.Err())
}
