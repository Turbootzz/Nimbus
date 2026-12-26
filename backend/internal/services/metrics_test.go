package services

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

// setupMetricsTestDB gives a user with two monitored services, one online
// and one offline, and returns their ids
func setupMetricsTestDB(t *testing.T) (db *sql.DB, online, offline string) {
	t.Helper()
	db = testutil.DB(t)
	user := testutil.ID("user-1")
	addUser(t, db, user, "user")
	services := repository.NewServiceRepository(db)
	online = addMetricsService(t, services, user, "Test Service 1", models.StatusOnline, true, nil)
	offline = addMetricsService(t, services, user, "Test Service 2", models.StatusOffline, true, nil)
	return db, online, offline
}

// addMetricsService creates a service through the repository, as the API does
func addMetricsService(t *testing.T, services *repository.ServiceRepository, userID, name, status string, monitored bool, groupID *string) string {
	t.Helper()
	service := &models.Service{
		UserID: userID, Name: name, URL: "http://example.com", Status: status, IconType: models.IconTypeEmoji,
		CardSize: models.CardSize2x1, GroupID: groupID, MonitoringEnabled: monitored, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, services.Create(context.Background(), service))
	return service.ID
}

func TestMetricsService_GetRecentStatusLogs(t *testing.T) {
	db, service1, _ := setupMetricsTestDB(t)
	defer db.Close()

	statusLogRepo := repository.NewStatusLogRepository(db)
	serviceRepo := repository.NewServiceRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	ctx := context.Background()

	// Insert test logs
	for i := 0; i < 10; i++ {
		responseTime := 100 + i*10
		log := &models.StatusLog{
			ServiceID:    service1,
			Status:       models.StatusOnline,
			ResponseTime: &responseTime,
			CheckedAt:    time.Now().Add(time.Duration(i) * time.Minute),
		}
		if err := statusLogRepo.Create(ctx, log); err != nil {
			t.Fatalf("Failed to create test log: %v", err)
		}
	}

	// Get recent logs
	logs, err := metricsService.GetRecentStatusLogs(ctx, service1, 5)
	if err != nil {
		t.Fatalf("Failed to get recent status logs: %v", err)
	}

	if len(logs) != 5 {
		t.Errorf("Expected 5 logs, got %d", len(logs))
	}

	// Verify logs are in descending order
	for i := 0; i < len(logs)-1; i++ {
		if logs[i].CheckedAt.Before(logs[i+1].CheckedAt) {
			t.Error("Expected logs to be in descending order by checked_at")
		}
	}
}

func TestMetricsService_GetLast24HoursUptime(t *testing.T) {
	db, service1, _ := setupMetricsTestDB(t)
	defer db.Close()

	statusLogRepo := repository.NewStatusLogRepository(db)
	serviceRepo := repository.NewServiceRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	ctx := context.Background()
	now := time.Now()

	// Insert test logs: 8 online, 2 offline in last 24 hours
	for i := 0; i < 10; i++ {
		status := models.StatusOnline
		if i < 2 {
			status = models.StatusOffline
		}

		responseTime := 100
		log := &models.StatusLog{
			ServiceID:    service1,
			Status:       status,
			ResponseTime: &responseTime,
			CheckedAt:    now.Add(time.Duration(-i) * time.Hour),
		}
		if err := statusLogRepo.Create(ctx, log); err != nil {
			t.Fatalf("Failed to create test log: %v", err)
		}
	}

	// Get last 24 hours uptime
	uptime, err := metricsService.GetLast24HoursUptime(ctx, service1)
	if err != nil {
		t.Fatalf("Failed to get last 24 hours uptime: %v", err)
	}

	expectedUptime := 80.0
	if uptime != expectedUptime {
		t.Errorf("Expected uptime %.2f%%, got %.2f%%", expectedUptime, uptime)
	}
}

func TestMetricsService_CleanupOldLogs(t *testing.T) {
	db, service1, _ := setupMetricsTestDB(t)
	defer db.Close()

	statusLogRepo := repository.NewStatusLogRepository(db)
	serviceRepo := repository.NewServiceRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	ctx := context.Background()
	now := time.Now()

	// Insert logs: some old, some recent
	for i := 0; i < 20; i++ {
		responseTime := 100
		checkedAt := now.Add(time.Duration(-i) * 24 * time.Hour)

		log := &models.StatusLog{
			ServiceID:    service1,
			Status:       models.StatusOnline,
			ResponseTime: &responseTime,
			CheckedAt:    checkedAt,
		}
		if err := statusLogRepo.Create(ctx, log); err != nil {
			t.Fatalf("Failed to create test log: %v", err)
		}
	}

	// Cleanup logs older than 7 days
	deletedCount, err := metricsService.CleanupOldLogs(ctx, 7)
	if err != nil {
		t.Fatalf("Failed to cleanup old logs: %v", err)
	}

	if deletedCount < 10 {
		t.Errorf("Expected at least 10 deleted logs, got %d", deletedCount)
	}

	// Verify remaining logs
	count, err := statusLogRepo.CountByServiceID(ctx, service1)
	if err != nil {
		t.Fatalf("Failed to count logs: %v", err)
	}

	expectedRemaining := 20 - deletedCount
	if count != expectedRemaining {
		t.Errorf("Expected %d remaining logs, got %d", expectedRemaining, count)
	}
}

func TestMetricsService_GetPrometheusMetrics(t *testing.T) {
	db, service1, _ := setupMetricsTestDB(t)
	defer db.Close()

	statusLogRepo := repository.NewStatusLogRepository(db)
	serviceRepo := repository.NewServiceRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	ctx := context.Background()

	// Update service with response time
	responseTime := 150
	_, err := db.Exec(`UPDATE services SET response_time = $1 WHERE id = $2`, responseTime, service1)
	if err != nil {
		t.Fatalf("Failed to update service: %v", err)
	}

	// Get Prometheus metrics
	metrics, err := metricsService.GetPrometheusMetrics(ctx)
	if err != nil {
		t.Fatalf("Failed to get Prometheus metrics: %v", err)
	}

	// Verify metrics
	if metrics.TotalServices != 2 {
		t.Errorf("Expected 2 total services, got %d", metrics.TotalServices)
	}

	if metrics.OnlineServices != 1 {
		t.Errorf("Expected 1 online service, got %d", metrics.OnlineServices)
	}

	if len(metrics.ServiceMetrics) != 2 {
		t.Errorf("Expected 2 service metrics, got %d", len(metrics.ServiceMetrics))
	}

	// Verify service metric details
	foundOnlineService := false
	for _, metric := range metrics.ServiceMetrics {
		if metric.ServiceID == service1 {
			foundOnlineService = true
			if metric.Status != "online" {
				t.Errorf("Expected status 'online', got '%s'", metric.Status)
			}
			if metric.IsOnline != 1 {
				t.Errorf("Expected is_online 1, got %d", metric.IsOnline)
			}
			if metric.ResponseTime != responseTime {
				t.Errorf("Expected response time %d, got %d", responseTime, metric.ResponseTime)
			}
		}
	}

	if !foundOnlineService {
		t.Error("Expected to find test-service-1 in metrics")
	}
}

func TestFormatPrometheusMetrics(t *testing.T) {
	metrics := &PrometheusMetrics{
		TotalServices:  2,
		OnlineServices: 1,
		ServiceMetrics: []ServiceMetric{
			{
				ServiceID:    "service-1",
				ServiceName:  "Test Service",
				ServiceURL:   "http://example.com",
				Status:       "online",
				IsOnline:     1,
				ResponseTime: 150,
			},
			{
				ServiceID:    "service-2",
				ServiceName:  "Test Service 2",
				ServiceURL:   "http://example2.com",
				Status:       "offline",
				IsOnline:     0,
				ResponseTime: 0,
			},
		},
	}

	output := FormatPrometheusMetrics(metrics)

	// Verify output contains expected content
	expectedStrings := []string{
		"# HELP nimbus_service_up",
		"# TYPE nimbus_service_up gauge",
		"nimbus_service_up{service_id=\"service-1\"",
		"nimbus_service_up{service_id=\"service-2\"",
		"# HELP nimbus_service_response_time_milliseconds",
		"# TYPE nimbus_service_response_time_milliseconds gauge",
		"nimbus_service_response_time_milliseconds{service_id=\"service-1\"",
		"# HELP nimbus_total_services",
		"# TYPE nimbus_total_services gauge",
		"nimbus_total_services 2",
		"# HELP nimbus_online_services",
		"# TYPE nimbus_online_services gauge",
		"nimbus_online_services 1",
	}

	for _, expected := range expectedStrings {
		if !containsString(output, expected) {
			t.Errorf("Expected output to contain '%s'", expected)
		}
	}
}

// TestMetricsService_GetPrometheusMetrics_FilterNonMonitored tests that services
// with monitoring disabled are NOT included in Prometheus metrics output
func TestMetricsService_GetPrometheusMetrics_FilterNonMonitored(t *testing.T) {
	db := testutil.DB(t)
	user := testutil.ID("user-1")
	addUser(t, db, user, "user")
	serviceRepo := repository.NewServiceRepository(db)

	// A mix of monitored and non-monitored services
	monitored1 := addMetricsService(t, serviceRepo, user, "Monitored Service", models.StatusOnline, true, nil)
	nonMonitored := addMetricsService(t, serviceRepo, user, "External Bookmark", models.StatusUnknown, false, nil)
	monitored2 := addMetricsService(t, serviceRepo, user, "Another Monitored", models.StatusOffline, true, nil)

	statusLogRepo := repository.NewStatusLogRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	ctx := context.Background()

	// Get Prometheus metrics
	metrics, err := metricsService.GetPrometheusMetrics(ctx)
	if err != nil {
		t.Fatalf("Failed to get Prometheus metrics: %v", err)
	}

	// Should only include 2 services (monitoring enabled)
	if metrics.TotalServices != 2 {
		t.Errorf("Expected 2 total services (monitored only), got %d", metrics.TotalServices)
	}

	// Only 1 online (monitored-1)
	if metrics.OnlineServices != 1 {
		t.Errorf("Expected 1 online service, got %d", metrics.OnlineServices)
	}

	// ServiceMetrics should only contain monitored services
	if len(metrics.ServiceMetrics) != 2 {
		t.Errorf("Expected 2 service metrics, got %d", len(metrics.ServiceMetrics))
	}

	// Verify non-monitored service is NOT in the metrics
	for _, metric := range metrics.ServiceMetrics {
		if metric.ServiceID == nonMonitored {
			t.Error("Non-monitored service should NOT appear in Prometheus metrics")
		}
	}

	// Verify monitored services are present
	foundMonitored1 := false
	foundMonitored2 := false
	for _, metric := range metrics.ServiceMetrics {
		if metric.ServiceID == monitored1 {
			foundMonitored1 = true
		}
		if metric.ServiceID == monitored2 {
			foundMonitored2 = true
		}
	}

	if !foundMonitored1 {
		t.Error("Expected monitored-1 to be in metrics")
	}
	if !foundMonitored2 {
		t.Error("Expected monitored-2 to be in metrics")
	}
}

// TestMetricsService_GetPrometheusMetrics_FilterByGroupMonitoring tests that services
// in groups with monitoring disabled are NOT included in Prometheus metrics,
// even if the service itself has monitoring enabled
func TestMetricsService_GetPrometheusMetrics_FilterByGroupMonitoring(t *testing.T) {
	db := testutil.DB(t)
	user := testutil.ID("user-1")
	addUser(t, db, user, "user")
	ctx := context.Background()

	// Groups - one with monitoring enabled, one disabled
	groups := repository.NewGroupRepository(db)
	now := time.Now()
	monitoredGroup := &models.Group{UserID: user, Name: "Monitored Group", Color: "#00ff00", MonitoringEnabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, groups.Create(ctx, monitoredGroup))
	notMonitoredGroup := &models.Group{UserID: user, Name: "Non-Monitored Group", Color: "#ff0000", MonitoringEnabled: false, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, groups.Create(ctx, notMonitoredGroup))

	// Services:
	// - service-1: in monitored group, monitoring enabled -> INCLUDED
	// - service-2: in NON-monitored group, monitoring enabled -> EXCLUDED (group disables it)
	// - service-3: no group, monitoring enabled -> INCLUDED
	serviceRepo := repository.NewServiceRepository(db)
	service1 := addMetricsService(t, serviceRepo, user, "In Monitored Group", models.StatusOnline, true, &monitoredGroup.ID)
	service2 := addMetricsService(t, serviceRepo, user, "In Non-Monitored Group", models.StatusOnline, true, &notMonitoredGroup.ID)
	service3 := addMetricsService(t, serviceRepo, user, "No Group Service", models.StatusOnline, true, nil)

	statusLogRepo := repository.NewStatusLogRepository(db)
	metricsService := NewMetricsService(statusLogRepo, serviceRepo)

	// Get Prometheus metrics
	metrics, err := metricsService.GetPrometheusMetrics(ctx)
	if err != nil {
		t.Fatalf("Failed to get Prometheus metrics: %v", err)
	}

	// Should only include 2 services (service-1 and service-3)
	// service-2 should be excluded because its group has monitoring disabled
	if metrics.TotalServices != 2 {
		t.Errorf("Expected 2 total services, got %d", metrics.TotalServices)
	}

	// All 2 should be online
	if metrics.OnlineServices != 2 {
		t.Errorf("Expected 2 online services, got %d", metrics.OnlineServices)
	}

	// Collect returned service IDs
	returnedIDs := make(map[string]bool)
	for _, m := range metrics.ServiceMetrics {
		returnedIDs[m.ServiceID] = true
	}

	// service-1 (in monitored group) should be included
	if !returnedIDs[service1] {
		t.Error("Expected service-1 (in monitored group) to be in metrics")
	}

	// service-2 (in non-monitored group) should be EXCLUDED
	if returnedIDs[service2] {
		t.Error("Expected service-2 (in non-monitored group) to NOT be in metrics")
	}

	// service-3 (no group) should be included
	if !returnedIDs[service3] {
		t.Error("Expected service-3 (no group) to be in metrics")
	}
}

// Helper function to check if string contains substring
func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr) && contains(s, substr))
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestMetricsService_LastCheckAndError(t *testing.T) {
	db, service1, service2 := setupMetricsTestDB(t)
	defer db.Close()

	statusLogRepo := repository.NewStatusLogRepository(db)
	metricsService := NewMetricsService(statusLogRepo, repository.NewServiceRepository(db))
	ctx := context.Background()
	now := time.Now()
	dayAgo := now.Add(-24 * time.Hour)

	lastCheck := func(serviceID string) *MetricsResponse {
		t.Helper()
		response := &MetricsResponse{ServiceID: serviceID, TimeRange: TimeRange{Start: dayAgo, End: now}}
		if err := metricsService.addLastCheck(ctx, response); err != nil {
			t.Fatalf("addLastCheck() error = %v", err)
		}
		return response
	}
	addLog := func(serviceID, status string, errorMessage *string, age time.Duration) {
		t.Helper()
		log := &models.StatusLog{ServiceID: serviceID, Status: status, ErrorMessage: errorMessage, CheckedAt: now.Add(-age)}
		if err := statusLogRepo.Create(ctx, log); err != nil {
			t.Fatalf("Failed to create test log: %v", err)
		}
	}
	message := func(s string) *string { return &s }

	// Never checked: nothing to report
	if response := lastCheck(service1); response.LastCheckedAt != nil || response.LastError != nil || response.LastErrorAt != nil {
		t.Errorf("unchecked service: got %+v, want no last check and no error", response)
	}

	addLog(service1, models.StatusOffline, message("too old to matter"), 30*time.Hour)
	addLog(service1, models.StatusOffline, message("connection refused"), 3*time.Hour)
	addLog(service1, models.StatusOffline, message("timeout"), 2*time.Hour)
	addLog(service1, models.StatusOffline, message(""), time.Hour)
	addLog(service1, models.StatusOnline, nil, time.Minute)
	// Another service's errors stay out
	addLog(service2, models.StatusOffline, message("other service"), time.Second)

	response := lastCheck(service1)
	if response.LastCheckedAt == nil || now.Sub(*response.LastCheckedAt).Round(time.Minute) != time.Minute {
		t.Errorf("LastCheckedAt = %v, want the check of a minute ago", response.LastCheckedAt)
	}
	if response.LastError == nil || *response.LastError != "timeout" {
		t.Errorf("LastError = %v, want the latest message, timeout", response.LastError)
	}
	if response.LastErrorAt == nil || now.Sub(*response.LastErrorAt).Round(time.Minute) != 2*time.Hour {
		t.Errorf("LastErrorAt = %v, want two hours ago", response.LastErrorAt)
	}

	// An error before the time range is not reported, the last check still is
	response = &MetricsResponse{ServiceID: service1, TimeRange: TimeRange{Start: now.Add(-90 * time.Minute), End: now}}
	if err := metricsService.addLastCheck(ctx, response); err != nil {
		t.Fatalf("addLastCheck() error = %v", err)
	}
	if response.LastError != nil || response.LastErrorAt != nil || response.LastCheckedAt == nil {
		t.Errorf("short range: got error %v at %v, last check %v", response.LastError, response.LastErrorAt, response.LastCheckedAt)
	}

	// An error after the time range is not reported either, the last check still is
	response = &MetricsResponse{ServiceID: service1, TimeRange: TimeRange{Start: dayAgo, End: now.Add(-150 * time.Minute)}}
	if err := metricsService.addLastCheck(ctx, response); err != nil {
		t.Fatalf("addLastCheck() error = %v", err)
	}
	if response.LastError == nil || *response.LastError != "connection refused" {
		t.Errorf("past range: LastError = %v, want connection refused", response.LastError)
	}
	if response.LastCheckedAt == nil || now.Sub(*response.LastCheckedAt).Round(time.Minute) != time.Minute {
		t.Errorf("past range: LastCheckedAt = %v, want the check of a minute ago", response.LastCheckedAt)
	}
}
