package repository

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests of the statements the repositories only have for PostgreSQL (arrays,
// ON CONFLICT on a partial index, row locks, date_trunc), also under
// concurrent use.

// seedUser adds a user and returns its id
func seedUser(t *testing.T, database *sql.DB, name string) string {
	t.Helper()
	id := testutil.ID(name)
	_, err := database.Exec(`INSERT INTO users (id, email, name, password, role) VALUES ($1, $2, $3, 'hash', 'user')`,
		id, name+"@example.com", name)
	require.NoError(t, err)
	return id
}

// setupTestDB has two users, user-1 and user-2
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	seedUser(t, db, "user-1")
	seedUser(t, db, "user-2")
	return db
}

func TestGroupRepository_DefaultGroupIsCreatedOnce(t *testing.T) {
	database := testutil.DB(t)
	groups := NewGroupRepository(database)
	ctx := context.Background()
	user := seedUser(t, database, "user-1")

	first, err := groups.EnsureDefaultGroup(ctx, user)
	require.NoError(t, err)
	assert.True(t, first.IsDefault)
	assert.Equal(t, 0, first.Position)

	// Asked again, also from many requests at once: the same row
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			group, err := groups.EnsureDefaultGroup(ctx, user)
			if assert.NoError(t, err) {
				ids[i] = group.ID
			}
		}()
	}
	wg.Wait()
	for _, id := range ids {
		assert.Equal(t, first.ID, id)
	}
	var defaults int
	require.NoError(t, database.QueryRow(`SELECT COUNT(*) FROM groups WHERE user_id = $1 AND is_default`, user).Scan(&defaults))
	assert.Equal(t, 1, defaults)
}

func TestGroupRepository_CreateGivesTheNextPosition(t *testing.T) {
	database := testutil.DB(t)
	groups := NewGroupRepository(database)
	ctx := context.Background()
	user := seedUser(t, database, "user-1")
	_, err := groups.EnsureDefaultGroup(ctx, user)
	require.NoError(t, err)

	// At once: they queue up for a position. With a lock on the last group
	// instead of the user, five of these six got position 2.
	var wg sync.WaitGroup
	for _, name := range []string{"Media", "Network", "Home", "Tools", "Games", "Work"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			group := &models.Group{UserID: user, Name: name, Color: "#3b82f6", MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
			assert.NoError(t, groups.Create(ctx, group))
		}()
	}
	wg.Wait()

	rows, err := database.Query(`SELECT position FROM groups WHERE user_id = $1 ORDER BY position`, user)
	require.NoError(t, err)
	defer rows.Close()
	var positions []int
	for rows.Next() {
		var position int
		require.NoError(t, rows.Scan(&position))
		positions = append(positions, position)
	}
	assert.Equal(t, []int{0, 1, 2, 3, 4, 5, 6}, positions)
}

func TestUpdatePositions_InOneStatement(t *testing.T) {
	database := testutil.DB(t)
	ctx := context.Background()
	user, other := seedUser(t, database, "user-1"), seedUser(t, database, "user-2")
	groups, services := NewGroupRepository(database), NewServiceRepository(database)

	group := func(owner, name string) string {
		t.Helper()
		g := &models.Group{UserID: owner, Name: name, Color: "#3b82f6", MonitoringEnabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, groups.Create(ctx, g))
		return g.ID
	}
	service := func(owner, name string) string {
		t.Helper()
		s := &models.Service{UserID: owner, Name: name, URL: "http://" + name + ".lan", Status: models.StatusUnknown, IconType: models.IconTypeEmoji, CardSize: "2x1", CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, services.Create(ctx, s))
		return s.ID
	}
	position := func(table, id string) int {
		t.Helper()
		var p int
		require.NoError(t, database.QueryRow(`SELECT position FROM `+table+` WHERE id = $1`, id).Scan(&p))
		return p
	}

	a, b, theirs := group(user, "A"), group(user, "B"), group(other, "Theirs")
	require.NoError(t, groups.UpdatePositions(ctx, user, map[string]int{a: 5, b: 2}))
	assert.Equal(t, 5, position("groups", a))
	assert.Equal(t, 2, position("groups", b))
	// Someone else's group in the list: nothing moves
	before := position("groups", theirs)
	assert.ErrorIs(t, groups.UpdatePositions(ctx, user, map[string]int{a: 0, theirs: 9}), sql.ErrNoRows)
	assert.Equal(t, 5, position("groups", a))
	assert.Equal(t, before, position("groups", theirs))
	assert.NoError(t, groups.UpdatePositions(ctx, user, map[string]int{}))

	x, y, notMine := service(user, "x"), service(user, "y"), service(other, "z")
	require.NoError(t, services.UpdatePositions(ctx, user, map[string]int{x: 7, y: 3}))
	assert.Equal(t, 7, position("services", x))
	assert.Equal(t, 3, position("services", y))
	before = position("services", notMine)
	assert.ErrorIs(t, services.UpdatePositions(ctx, user, map[string]int{x: 0, notMine: 9}), sql.ErrNoRows)
	assert.Equal(t, 7, position("services", x))
	assert.Equal(t, before, position("services", notMine))
}

func TestStatusLogRepository_GetAggregatedByInterval(t *testing.T) {
	database := testutil.DB(t)
	ctx := context.Background()
	user := seedUser(t, database, "user-1")
	service := &models.Service{UserID: user, Name: "NAS", URL: "http://nas.lan", Status: models.StatusUnknown, IconType: models.IconTypeEmoji, CardSize: "2x1", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, NewServiceRepository(database).Create(ctx, service))
	logs := NewStatusLogRepository(database)

	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	add := func(minute int, status string, responseTime int) {
		t.Helper()
		entry := &models.StatusLog{ServiceID: service.ID, Status: status, CheckedAt: start.Add(time.Duration(minute) * time.Minute)}
		if responseTime > 0 {
			entry.ResponseTime = &responseTime
		}
		require.NoError(t, logs.Create(ctx, entry))
	}
	// 10:00-10:05: two online; 10:05-10:10: one online, one offline; 10:15: one offline
	add(1, models.StatusOnline, 100)
	add(4, models.StatusOnline, 300)
	add(6, models.StatusOnline, 50)
	add(9, models.StatusOffline, 0)
	add(15, models.StatusOffline, 0)
	add(70, models.StatusOnline, 10) // outside the range asked for

	buckets, err := logs.GetAggregatedByInterval(ctx, service.ID, start, start.Add(time.Hour), 5)
	require.NoError(t, err)
	require.Len(t, buckets, 3)

	type bucket struct {
		minute        int
		checks        int
		online        int
		uptime        float64
		avgResponseMs float64
	}
	var got []bucket
	for _, b := range buckets {
		got = append(got, bucket{
			minute:        int(b["timestamp"].(time.Time).Sub(start).Minutes()),
			checks:        b["check_count"].(int),
			online:        b["online_count"].(int),
			uptime:        b["uptime_percentage"].(float64),
			avgResponseMs: b["avg_response_time"].(float64),
		})
	}
	assert.Equal(t, []bucket{
		{minute: 0, checks: 2, online: 2, uptime: 100, avgResponseMs: 200},
		{minute: 5, checks: 2, online: 1, uptime: 50, avgResponseMs: 50},
		{minute: 15, checks: 1, online: 0, uptime: 0, avgResponseMs: 0},
	}, got)
}
