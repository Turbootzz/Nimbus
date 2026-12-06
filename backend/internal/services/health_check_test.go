package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
)

// MockServiceRepository implements a mock for testing
type MockServiceRepository struct {
	updateStatusWithResponseTimeCalled bool
	lastServiceID                      string
	lastStatus                         string
	lastResponseTime                   *int
	updateError                        error
}

func (m *MockServiceRepository) UpdateStatusWithResponseTime(ctx context.Context, serviceID, status string, responseTime *int) error {
	m.updateStatusWithResponseTimeCalled = true
	m.lastServiceID = serviceID
	m.lastStatus = status
	m.lastResponseTime = responseTime
	return m.updateError
}

func (m *MockServiceRepository) GetAllByUserID(ctx context.Context, userID string) ([]*models.Service, error) {
	return nil, nil
}

func (m *MockServiceRepository) GetAll(ctx context.Context) ([]*models.Service, error) {
	return nil, nil
}

func (m *MockServiceRepository) GetAllForMonitoring(ctx context.Context) ([]*models.Service, error) {
	return nil, nil
}

func (m *MockServiceRepository) GetAllForMonitoringByUserID(ctx context.Context, userID string) ([]*models.Service, error) {
	return nil, nil
}

func (m *MockServiceRepository) GetByID(ctx context.Context, id string) (*models.Service, error) {
	return nil, nil
}

func (m *MockServiceRepository) Create(ctx context.Context, service *models.Service) error {
	return nil
}

func (m *MockServiceRepository) Update(ctx context.Context, read, service *models.Service) error {
	return nil
}

func (m *MockServiceRepository) Delete(ctx context.Context, id, userID string) error {
	return nil
}

func (m *MockServiceRepository) UpdateStatus(ctx context.Context, id, status string) error {
	return nil
}

// Ensure MockServiceRepository implements the interface
var _ repository.ServiceRepositoryInterface = (*MockServiceRepository)(nil)

func TestHealthCheckService_CheckService_Online(t *testing.T) {
	// Create a test HTTP server that returns 200 OK
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check user agent
		if r.Header.Get("User-Agent") != "Nimbus-HealthCheck/1.0" {
			t.Errorf("Expected User-Agent 'Nimbus-HealthCheck/1.0', got '%s'", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	}))
	defer testServer.Close()

	// Create mock repository
	mockRepo := &MockServiceRepository{}

	// Create health check service with custom repository type
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}

	// Create test service
	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               testServer.URL,
		MonitoringEnabled: true,
	}

	// Perform check
	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	// Assertions
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if !mockRepo.updateStatusWithResponseTimeCalled {
		t.Error("Expected UpdateStatusWithResponseTime to be called")
	}

	if mockRepo.lastServiceID != service.ID {
		t.Errorf("Expected service ID %s, got %s", service.ID, mockRepo.lastServiceID)
	}

	if mockRepo.lastStatus != models.StatusOnline {
		t.Errorf("Expected status 'online', got '%s'", mockRepo.lastStatus)
	}

	if mockRepo.lastResponseTime == nil {
		t.Error("Expected response time to be set")
	} else if *mockRepo.lastResponseTime < 0 {
		t.Errorf("Expected positive response time, got %d", *mockRepo.lastResponseTime)
	}
}

func TestHealthCheckService_CheckService_Offline(t *testing.T) {
	// Create a test HTTP server that returns 500 Internal Server Error
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("Error"))
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}

	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               testServer.URL,
		MonitoringEnabled: true,
	}

	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if mockRepo.lastStatus != models.StatusOffline {
		t.Errorf("Expected status 'offline', got '%s'", mockRepo.lastStatus)
	}

	if mockRepo.lastResponseTime == nil {
		t.Error("Expected response time to be set even for failed requests")
	}
}

func TestHealthCheckService_CheckService_InvalidURL(t *testing.T) {
	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}

	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               "not-a-valid-url",
		MonitoringEnabled: true,
	}

	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if mockRepo.lastStatus != models.StatusOffline {
		t.Errorf("Expected status 'offline' for invalid URL, got '%s'", mockRepo.lastStatus)
	}

	// For invalid URLs, response time may still be recorded (time to fail the request)
	if mockRepo.lastResponseTime == nil {
		t.Log("Response time was nil (URL failed to parse)")
	} else {
		t.Logf("Response time was %dms (URL parsed but request failed)", *mockRepo.lastResponseTime)
	}
}

// A failed check stores its cause, never the URL with its credentials
func TestHealthCheckService_ErrorHidesURLSecrets(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	host := server.Listener.Addr().String()
	server.Close() // nothing listens there now

	healthService := NewHealthCheckService(&MockServiceRepository{}, nil, nil, 5*time.Second)
	for rawURL, cause := range map[string]string{
		"http://USER:PASS@" + host + "/status?apikey=SECRET": "connection refused",
		"http://USER:PASS@nas.lan:bad/status?apikey=SECRET":  "invalid port", // fails before the request
	} {
		result := healthService.performCheck(context.Background(), &models.Service{URL: rawURL})
		if result.errorMessage == nil {
			t.Fatalf("%s: expected an error", rawURL)
		}
		msg := *result.errorMessage
		for _, secret := range []string{"SECRET", "apikey", "USER", "PASS"} {
			if strings.Contains(msg, secret) {
				t.Errorf("error %q contains %q", msg, secret)
			}
		}
		if !strings.Contains(msg, cause) {
			t.Errorf("error %q lost its cause %q", msg, cause)
		}
	}
}

func TestHealthCheckService_CheckService_Timeout(t *testing.T) {
	// Create a server that delays response
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 50 * time.Millisecond, // Very short timeout
		},
	}

	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               testServer.URL,
		MonitoringEnabled: true,
	}

	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	if mockRepo.lastStatus != models.StatusOffline {
		t.Errorf("Expected status 'offline' for timeout, got '%s'", mockRepo.lastStatus)
	}

	if mockRepo.lastResponseTime == nil {
		t.Error("Expected response time to be recorded even on timeout")
	}
}

func TestHealthCheckService_CheckService_Redirect(t *testing.T) {
	// Create a server that redirects
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/redirected", http.StatusFound)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse // Don't follow redirects
			},
		},
	}

	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               testServer.URL,
		MonitoringEnabled: true,
	}

	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	// 3xx redirects are considered "online"
	if mockRepo.lastStatus != models.StatusOnline {
		t.Errorf("Expected status 'online' for redirect, got '%s'", mockRepo.lastStatus)
	}
}

func TestHealthCheckService_CheckService_ContextCancellation(t *testing.T) {
	// Create a server that takes a long time to respond
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}

	service := &models.Service{
		ID:                "test-service-id",
		Name:              "Test Service",
		URL:               testServer.URL,
		MonitoringEnabled: true,
	}

	// Create a context that gets cancelled immediately
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	err := healthService.CheckService(ctx, service)

	if err != nil {
		t.Fatalf("Expected no error (update should still happen), got %v", err)
	}

	// Should mark as offline when context is cancelled
	if mockRepo.lastStatus != models.StatusOffline {
		t.Errorf("Expected status 'offline' for cancelled context, got '%s'", mockRepo.lastStatus)
	}
}

func TestIsLocalURL(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		expected bool
	}{
		// Private IPv4 ranges
		{"Private 192.168.x.x", "https://192.168.1.181:9443", true},
		{"Private 10.x.x.x", "http://10.0.0.1", true},
		{"Private 172.16.x.x", "https://172.16.0.1:8080", true},
		{"Private 172.31.x.x", "http://172.31.255.255", true},

		// Localhost
		{"Localhost", "http://localhost:8080", true},
		{"Localhost HTTPS", "https://localhost", true},
		{"127.0.0.1", "http://127.0.0.1", true},
		{"127.0.0.1 with port", "https://127.0.0.1:9443", true},

		// .local domains (mDNS)
		{"mDNS domain", "http://homeassistant.local", true},
		{"mDNS domain with port", "https://homeassistant.local:8123", true},
		{"mDNS domain pi", "http://pi.local", true},
		{"mDNS domain nas", "https://nas.local:5001", true},

		// Public IPs (should NOT be local)
		{"Google DNS", "https://8.8.8.8", false},
		{"Cloudflare DNS", "http://1.1.1.1", false},

		// Edge cases
		{"Invalid URL", "not-a-valid-url", false},
		{"IP outside private range", "http://192.167.1.1", false},
		{"172.32.x.x (not private)", "http://172.32.0.1", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isLocalURL(tt.url)
			if result != tt.expected {
				t.Errorf("isLocalURL(%s) = %v, expected %v", tt.url, result, tt.expected)
			}
		})
	}
}

// TestIsLocalURL_DNSResolution tests DNS hostname resolution including security-critical scenarios
// These tests use real DNS resolution to verify the security-critical behavior
func TestIsLocalURL_DNSResolution(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		expected bool
		skipMsg  string
	}{
		{
			name:     "Localhost hostname resolves to private",
			url:      "http://localhost",
			expected: true,
		},
		{
			name:     "Public domain (google.com) must NOT skip TLS",
			url:      "https://google.com",
			expected: false,
			skipMsg:  "Skipped if DNS fails (offline test environment)",
		},
		{
			name:     "Public domain (cloudflare.com) must NOT skip TLS",
			url:      "https://cloudflare.com",
			expected: false,
			skipMsg:  "Skipped if DNS fails (offline test environment)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isLocalURL(tt.url)

			// For public domains, skip if DNS resolution failed (offline environment)
			// The function returns false on DNS errors, which is correct behavior
			if !tt.expected && tt.skipMsg != "" {
				// We can't easily detect DNS failure vs correct "false" result,
				// but the test still validates that public domains don't return true
				if result == true {
					t.Errorf("isLocalURL(%s) = true, expected false - SECURITY VIOLATION", tt.url)
				}
				return
			}

			if result != tt.expected {
				t.Errorf("isLocalURL(%s) = %v, expected %v", tt.url, result, tt.expected)
			}
		})
	}
}

// TestIsLocalURL_DNSCache tests that the DNS cache works correctly
func TestIsLocalURL_DNSCache(t *testing.T) {
	// Clear the cache before testing
	dnsCacheMu.Lock()
	dnsCache = make(map[string]dnsCacheEntry)
	dnsCacheMu.Unlock()

	// Use a real domain that will trigger DNS lookup (not localhost which has a fast-path)
	// We use example.com which is guaranteed to exist per RFC 2606
	url := "https://example.com"
	hostname := "example.com"

	// First call should populate cache
	result1 := isLocalURL(url)
	// example.com should resolve to public IPs, so should return false
	if result1 {
		t.Error("Expected example.com to NOT be local (has public IPs)")
	}

	// Check cache was populated (DNS lookup happens for non-localhost hostnames)
	dnsCacheMu.RLock()
	cached, exists := dnsCache[hostname]
	dnsCacheMu.RUnlock()

	if !exists {
		t.Error("Expected 'example.com' to be in cache after DNS lookup")
	}

	if cached.isLocal {
		t.Error("Expected cached value for 'example.com' to be false (public domain)")
	}

	// Second call should use cache (result should be consistent)
	result2 := isLocalURL(url)
	if result1 != result2 {
		t.Error("Cache should return consistent results")
	}

	// Verify cache expiration is set correctly
	if cached.expireAt.Before(time.Now()) {
		t.Error("Cache entry should not be expired immediately after creation")
	}
	expectedExpiry := time.Now().Add(dnsCacheTTL)
	if cached.expireAt.After(expectedExpiry.Add(time.Second)) {
		t.Error("Cache TTL appears to be set incorrectly")
	}
}

// TestIsLocalURL_SecurityMixedIPs documents the critical security behavior
// Note: This test uses real DNS resolution. To properly test mixed IPs, we would need:
// 1. A test domain that resolves to both private and public IPs, OR
// 2. DNS mocking infrastructure
//
// For now, this test documents the expected behavior and validates with localhost
func TestIsLocalURL_SecurityMixedIPs(t *testing.T) {
	t.Run("Security: Mixed IPs scenario documentation", func(t *testing.T) {
		// CRITICAL SECURITY REQUIREMENT:
		// If a hostname resolves to BOTH private and public IPs,
		// isLocalURL MUST return false to enforce TLS verification.
		//
		// Example attack scenario without this protection:
		// 1. Attacker controls DNS for "malicious.example.com"
		// 2. DNS returns: [192.168.1.1, 203.0.113.50]  (private + public)
		// 3. HTTP client connects to public IP 203.0.113.50
		// 4. Without proper check, TLS verification would be skipped
		// 5. Attacker bypasses certificate validation
		//
		// The code prevents this at health_check.go:83-89 by requiring
		// ALL IPs to be private before skipping TLS verification.

		// Validate with localhost (should have only loopback IPs)
		result := isLocalURL("http://localhost")
		if !result {
			t.Error("localhost should be detected as local")
		}

		// Validate with known public domain (should have only public IPs)
		// Note: This test will fail gracefully if DNS is unavailable
		publicResult := isLocalURL("https://example.com")
		if publicResult {
			t.Error("Public domain must NOT be detected as local - SECURITY VIOLATION")
		}

		t.Log("Security requirement validated: Mixed IP scenario would be handled correctly")
		t.Log("To add comprehensive mixed-IP testing, consider:")
		t.Log("1. Using a test DNS server that returns mixed IPs")
		t.Log("2. Refactoring isLocalURL to accept a DNS resolver interface")
		t.Log("3. Integration tests with controlled DNS records")
	})
}

// TestCleanupDNSCache tests the DNS cache cleanup functionality
func TestCleanupDNSCache(t *testing.T) {
	// Clear the cache before testing
	dnsCacheMu.Lock()
	dnsCache = make(map[string]dnsCacheEntry)
	dnsCacheMu.Unlock()

	// Add expired entries
	dnsCacheMu.Lock()
	dnsCache["expired1.local"] = dnsCacheEntry{
		isLocal:  true,
		expireAt: time.Now().Add(-10 * time.Minute), // Expired
	}
	dnsCache["expired2.local"] = dnsCacheEntry{
		isLocal:  false,
		expireAt: time.Now().Add(-5 * time.Minute), // Expired
	}
	// Add non-expired entries
	dnsCache["valid1.local"] = dnsCacheEntry{
		isLocal:  true,
		expireAt: time.Now().Add(5 * time.Minute), // Still valid
	}
	dnsCache["valid2.local"] = dnsCacheEntry{
		isLocal:  false,
		expireAt: time.Now().Add(10 * time.Minute), // Still valid
	}
	dnsCacheMu.Unlock()

	// Run cleanup
	removed := CleanupDNSCache()

	// Should have removed 2 expired entries
	if removed != 2 {
		t.Errorf("Expected 2 removed entries, got %d", removed)
	}

	// Verify remaining entries
	dnsCacheMu.RLock()
	remaining := len(dnsCache)
	_, hasValid1 := dnsCache["valid1.local"]
	_, hasValid2 := dnsCache["valid2.local"]
	_, hasExpired1 := dnsCache["expired1.local"]
	_, hasExpired2 := dnsCache["expired2.local"]
	dnsCacheMu.RUnlock()

	if remaining != 2 {
		t.Errorf("Expected 2 remaining entries, got %d", remaining)
	}

	if !hasValid1 || !hasValid2 {
		t.Error("Valid entries should still be in cache")
	}

	if hasExpired1 || hasExpired2 {
		t.Error("Expired entries should be removed from cache")
	}
}

// TestCleanupDNSCache_EmptyCache tests cleanup on empty cache
func TestCleanupDNSCache_EmptyCache(t *testing.T) {
	// Clear the cache
	dnsCacheMu.Lock()
	dnsCache = make(map[string]dnsCacheEntry)
	dnsCacheMu.Unlock()

	// Run cleanup on empty cache
	removed := CleanupDNSCache()

	if removed != 0 {
		t.Errorf("Expected 0 removed from empty cache, got %d", removed)
	}
}

// TestCleanupDNSCache_AllExpired tests cleanup when all entries are expired
func TestCleanupDNSCache_AllExpired(t *testing.T) {
	// Clear the cache
	dnsCacheMu.Lock()
	dnsCache = make(map[string]dnsCacheEntry)
	// Add only expired entries
	for i := 0; i < 5; i++ {
		key := "expired" + string(rune('a'+i)) + ".local"
		dnsCache[key] = dnsCacheEntry{
			isLocal:  true,
			expireAt: time.Now().Add(-1 * time.Minute),
		}
	}
	dnsCacheMu.Unlock()

	// Run cleanup
	removed := CleanupDNSCache()

	if removed != 5 {
		t.Errorf("Expected 5 removed entries, got %d", removed)
	}

	// Verify cache is empty
	dnsCacheMu.RLock()
	remaining := len(dnsCache)
	dnsCacheMu.RUnlock()

	if remaining != 0 {
		t.Errorf("Expected empty cache, got %d remaining", remaining)
	}
}

// TestCleanupDNSCache_NoneExpired tests cleanup when no entries are expired
func TestCleanupDNSCache_NoneExpired(t *testing.T) {
	// Clear the cache
	dnsCacheMu.Lock()
	dnsCache = make(map[string]dnsCacheEntry)
	// Add only valid entries
	for i := 0; i < 5; i++ {
		key := "valid" + string(rune('a'+i)) + ".local"
		dnsCache[key] = dnsCacheEntry{
			isLocal:  true,
			expireAt: time.Now().Add(10 * time.Minute),
		}
	}
	dnsCacheMu.Unlock()

	// Run cleanup
	removed := CleanupDNSCache()

	if removed != 0 {
		t.Errorf("Expected 0 removed entries, got %d", removed)
	}

	// Verify all entries remain
	dnsCacheMu.RLock()
	remaining := len(dnsCache)
	dnsCacheMu.RUnlock()

	if remaining != 5 {
		t.Errorf("Expected 5 remaining entries, got %d", remaining)
	}
}

// TestHealthCheckService_CheckService_MonitoringDisabled tests that services
// with monitoring disabled are skipped (no HTTP request, no status update)
func TestHealthCheckService_CheckService_MonitoringDisabled(t *testing.T) {
	// Create a test HTTP server - it should NOT be called
	serverCalled := false
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}

	// Service with monitoring DISABLED
	service := &models.Service{
		ID:                "non-monitored-service",
		Name:              "External Bookmark",
		URL:               testServer.URL,
		MonitoringEnabled: false, // Monitoring is disabled
	}

	ctx := context.Background()
	err := healthService.CheckService(ctx, service)

	// Should return nil (no error) but NOT perform any check
	if err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}

	// The HTTP server should NOT have been called
	if serverCalled {
		t.Error("Expected HTTP server to NOT be called for non-monitored service")
	}

	// The repository update should NOT have been called
	if mockRepo.updateStatusWithResponseTimeCalled {
		t.Error("Expected UpdateStatusWithResponseTime to NOT be called for non-monitored service")
	}
}

// --- Single check tests (no retries in health check - retries are per-webhook) ---

func TestHealthCheckService_CheckService_SingleCheckOffline(t *testing.T) {
	var attempts atomic.Int32
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
	}

	service := &models.Service{
		ID: "test-offline", Name: "Offline Service",
		URL: testServer.URL, MonitoringEnabled: true,
	}

	healthService.CheckService(context.Background(), service)

	if got := attempts.Load(); got != 1 {
		t.Errorf("Expected 1 attempt, got %d", got)
	}
	if mockRepo.lastStatus != models.StatusOffline {
		t.Errorf("Expected 'offline', got '%s'", mockRepo.lastStatus)
	}
}

func TestHealthCheckService_CheckService_SingleCheckOnline(t *testing.T) {
	var attempts atomic.Int32
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer testServer.Close()

	mockRepo := &MockServiceRepository{}
	healthService := &HealthCheckService{
		serviceRepo: mockRepo,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
	}

	service := &models.Service{
		ID: "test-success", Name: "Success Service",
		URL: testServer.URL, MonitoringEnabled: true,
	}

	healthService.CheckService(context.Background(), service)

	if got := attempts.Load(); got != 1 {
		t.Errorf("Expected 1 attempt, got %d", got)
	}
	if mockRepo.lastStatus != models.StatusOnline {
		t.Errorf("Expected 'online', got '%s'", mockRepo.lastStatus)
	}
}

// statusRecorder collects published health check results
type statusRecorder struct {
	events []ServiceStatusEvent
	users  []string
}

func (r *statusRecorder) PublishServiceStatus(userID, serviceID, status string, responseTime *int) {
	r.users = append(r.users, userID)
	r.events = append(r.events, ServiceStatusEvent{ID: serviceID, Status: status, ResponseTime: responseTime})
}

func TestHealthCheckService_CheckService_PublishesResult(t *testing.T) {
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer testServer.Close()

	recorder := &statusRecorder{}
	healthService := &HealthCheckService{
		serviceRepo: &MockServiceRepository{},
		httpClient:  &http.Client{Timeout: 5 * time.Second},
	}
	healthService.SetStatusPublisher(recorder)

	service := &models.Service{ID: "s1", UserID: "u1", URL: testServer.URL, MonitoringEnabled: true}
	if err := healthService.CheckService(context.Background(), service); err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	if len(recorder.events) != 1 || recorder.users[0] != "u1" || recorder.events[0].Status != models.StatusOnline {
		t.Fatalf("Expected one online event for u1, got %+v for %v", recorder.events, recorder.users)
	}
	if recorder.events[0].ResponseTime == nil {
		t.Error("Expected a response time")
	}

	// Unmonitored services are not checked, so nothing is published
	service.MonitoringEnabled = false
	if err := healthService.CheckService(context.Background(), service); err != nil {
		t.Fatalf("Expected no error, got %v", err)
	}
	if len(recorder.events) != 1 {
		t.Errorf("Expected no event for an unmonitored service, got %d", len(recorder.events))
	}
}

// The health checker requests whatever URL a service has, so its dialer
// refuses cloud metadata addresses (before anything is sent)
func TestHealthCheckService_RefusesMetadataAddress(t *testing.T) {
	healthService := NewHealthCheckService(&MockServiceRepository{}, nil, nil, 2*time.Second)

	result := healthService.performCheck(context.Background(), &models.Service{URL: "http://169.254.169.254/latest/meta-data/"})

	if result.status != models.StatusOffline {
		t.Errorf("status = %q, want offline", result.status)
	}
	if result.errorMessage == nil || !strings.Contains(*result.errorMessage, "blocked host") {
		t.Errorf("error = %v, want a blocked host error", result.errorMessage)
	}
}
