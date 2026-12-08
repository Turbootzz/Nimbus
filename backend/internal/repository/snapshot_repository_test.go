package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotRepository_UpsertAndList(t *testing.T) {
	repo := NewSnapshotRepository(setupWidgetTestDB(t))
	ctx := context.Background()
	at := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)

	snap := &models.Snapshot{SourceKind: "widget", SourceID: testutil.ID("w1"), UserID: testutil.ID("user-1"), Payload: json.RawMessage(`{"t":12}`), FetchedAt: at}
	require.NoError(t, repo.Upsert(ctx, snap))

	// Second write replaces the first: failed fetch, payload kept by the caller
	snap.Error = "timeout"
	snap.FetchedAt = at.Add(time.Minute)
	require.NoError(t, repo.Upsert(ctx, snap))
	require.NoError(t, repo.Upsert(ctx, &models.Snapshot{SourceKind: "integration", SourceID: testutil.ID("i1"), UserID: testutil.ID("user-2"), Error: "down", FetchedAt: at}))

	list, err := repo.ListAll(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	byKey := map[string]models.Snapshot{}
	for _, s := range list {
		byKey[s.Key()] = s
	}
	w := byKey["widget:"+testutil.ID("w1")]
	assert.Equal(t, testutil.ID("user-1"), w.UserID)
	assert.JSONEq(t, `{"t":12}`, string(w.Payload))
	assert.Equal(t, "timeout", w.Error)
	assert.True(t, w.FetchedAt.Equal(at.Add(time.Minute)))

	i := byKey["integration:"+testutil.ID("i1")]
	assert.Nil(t, i.Payload, "no payload stays NULL")
	assert.Equal(t, "down", i.Error)
}

func TestSnapshotRepository_PruneOrphans(t *testing.T) {
	db := setupWidgetTestDB(t)
	repo := NewSnapshotRepository(db)
	widgets := NewWidgetRepository(db)
	ctx := context.Background()

	live := newTestWidget(testutil.ID("user-1"), "weather")
	require.NoError(t, widgets.Create(ctx, live, 10))
	integration := createTestIntegration(t, NewIntegrationRepository(db), testutil.ID("user-1"), "Live", nil)

	for _, s := range []models.Snapshot{
		{SourceKind: "widget", SourceID: live.ID},
		{SourceKind: "widget", SourceID: testutil.ID("w-deleted")},
		{SourceKind: "integration", SourceID: integration.ID},
		{SourceKind: "integration", SourceID: testutil.ID("i-deleted")},
	} {
		s.UserID = testutil.ID("user-1")
		s.FetchedAt = time.Now()
		require.NoError(t, repo.Upsert(ctx, &s))
	}

	pruned, err := repo.PruneOrphans(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(2), pruned)

	list, err := repo.ListAll(ctx)
	require.NoError(t, err)
	var keys []string
	for _, s := range list {
		keys = append(keys, s.Key())
	}
	assert.ElementsMatch(t, []string{"widget:" + live.ID, "integration:" + integration.ID}, keys)
}

func TestWidgetRepository_ListEnabled(t *testing.T) {
	repo := NewWidgetRepository(setupWidgetTestDB(t))
	ctx := context.Background()

	on := newTestWidget(testutil.ID("user-1"), "weather")
	require.NoError(t, repo.Create(ctx, on, 10))
	other := newTestWidget(testutil.ID("user-2"), "weather")
	require.NoError(t, repo.Create(ctx, other, 10))
	off := newTestWidget(testutil.ID("user-1"), "weather")
	off.Enabled = false
	require.NoError(t, repo.Create(ctx, off, 10))

	list, err := repo.ListEnabled(ctx)
	require.NoError(t, err)
	var ids []string
	for _, w := range list {
		ids = append(ids, w.ID)
	}
	assert.ElementsMatch(t, []string{on.ID, other.ID}, ids, "all users, enabled only")
}
