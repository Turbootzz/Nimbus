package services

import (
	"context"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMetricsOnPostgres returns the metrics service on a migrated database
// with one user and one service, and the id of that service.
func newMetricsOnPostgres(t *testing.T) (*MetricsService, *repository.StatusLogRepository, string) {
	t.Helper()
	database := testutil.DB(t)
	user := testutil.ID("user-1")
	_, err := database.Exec(`INSERT INTO users (id, email, name, password, role) VALUES ($1, 'metrics@example.com', 'User', 'hash', 'user')`, user)
	require.NoError(t, err)

	services := repository.NewServiceRepository(database)
	service := &models.Service{UserID: user, Name: "NAS", URL: "http://nas.lan", Status: models.StatusUnknown, IconType: models.IconTypeEmoji, CardSize: "2x1", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, services.Create(context.Background(), service))
	logs := repository.NewStatusLogRepository(database)
	return NewMetricsService(logs, services), logs, service.ID
}

// GetServiceMetrics buckets the checks with date_trunc, which only
// PostgreSQL has: this is the whole path the metrics page reads.
func TestMetricsService_GetServiceMetrics(t *testing.T) {
	metrics, logs, serviceID := newMetricsOnPostgres(t)
	ctx := context.Background()

	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	add := func(after time.Duration, status string, responseTime int, message string) {
		t.Helper()
		entry := &models.StatusLog{ServiceID: serviceID, Status: status, CheckedAt: start.Add(after)}
		if responseTime > 0 {
			entry.ResponseTime = &responseTime
		}
		if message != "" {
			entry.ErrorMessage = &message
		}
		require.NoError(t, logs.Create(ctx, entry))
	}
	add(-30*time.Minute, models.StatusOffline, 0, "before the range")
	add(1*time.Minute, models.StatusOnline, 100, "")
	add(2*time.Minute, models.StatusOnline, 300, "")
	add(31*time.Minute, models.StatusOffline, 0, "HTTP 503")

	got, err := metrics.GetServiceMetrics(ctx, serviceID, start, start.Add(time.Hour), 5)
	require.NoError(t, err)
	assert.Equal(t, 3, got.TotalChecks)
	assert.Equal(t, 2, got.OnlineCount)
	assert.Equal(t, 1, got.OfflineCount)
	assert.InDelta(t, 66.67, got.UptimePercentage, 0.01)
	assert.InDelta(t, 200, got.AvgResponseTime, 0.01)
	assert.InDelta(t, 100, got.MinResponseTime, 0.01)
	assert.InDelta(t, 300, got.MaxResponseTime, 0.01)

	// Two buckets of five minutes: 0-5 and 30-35
	if assert.Len(t, got.DataPoints, 2) {
		first, second := got.DataPoints[0], got.DataPoints[1]
		assert.True(t, first.Timestamp.Equal(start), "first bucket at %s, want %s", first.Timestamp, start)
		assert.Equal(t, 2, first.CheckCount)
		assert.InDelta(t, 100, first.UptimePercentage, 0.01)
		assert.InDelta(t, 200, first.AvgResponseTime, 0.01)
		assert.True(t, second.Timestamp.Equal(start.Add(30*time.Minute)))
		assert.Equal(t, 1, second.CheckCount)
		assert.Equal(t, 0, second.OnlineCount)
	}

	if assert.NotNil(t, got.LastCheckedAt) {
		assert.True(t, got.LastCheckedAt.Equal(start.Add(31*time.Minute)))
	}
	if assert.NotNil(t, got.LastError) {
		assert.Equal(t, "HTTP 503", *got.LastError)
	}

	_, err = metrics.GetServiceMetrics(ctx, serviceID, start, start.Add(time.Hour), 0)
	assert.Error(t, err, "an interval of 0 would divide by zero in SQL")
}

func TestMetricsService_GetServiceMetrics_NoData(t *testing.T) {
	metrics, _, serviceID := newMetricsOnPostgres(t)

	end := time.Now()
	got, err := metrics.GetServiceMetrics(context.Background(), serviceID, end.Add(-time.Hour), end, 5)
	require.NoError(t, err)
	assert.Equal(t, 0, got.TotalChecks)
	assert.Zero(t, got.UptimePercentage)
	assert.Empty(t, got.DataPoints)
	assert.Nil(t, got.LastCheckedAt)
	assert.Nil(t, got.LastError)
}
