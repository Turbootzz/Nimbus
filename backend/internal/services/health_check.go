package services

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/utils"
)

// Max bytes to drain from response body for connection reuse (1MB)
const maxDrainBytes = 1 << 20

// DNS lookup cache entry
type dnsCacheEntry struct {
	isLocal  bool
	expireAt time.Time
}

// Global DNS cache with 5-minute TTL
var (
	dnsCacheMu  sync.RWMutex
	dnsCache    = make(map[string]dnsCacheEntry)
	dnsCacheTTL = 5 * time.Minute
)

// CleanupDNSCache removes expired entries from the DNS cache.
// Called periodically to prevent memory growth from stale entries.
func CleanupDNSCache() int {
	dnsCacheMu.Lock()
	defer dnsCacheMu.Unlock()

	now := time.Now()
	removed := 0
	for host, entry := range dnsCache {
		if now.After(entry.expireAt) {
			delete(dnsCache, host)
			removed++
		}
	}
	return removed
}

// checkResult holds the outcome of a single health check attempt
type checkResult struct {
	status       string
	responseTime *int
	errorMessage *string
	// certExpiresAt is when the certificate of an HTTPS check ends (personal fork)
	certExpiresAt *time.Time
}

// StatusPublisher is told about every health check result, so open
// dashboards update without polling
type StatusPublisher interface {
	PublishServiceStatus(userID, serviceID, status string, responseTime *int)
}

// HealthCheckService handles health checking of services
type HealthCheckService struct {
	serviceRepo         repository.ServiceRepositoryInterface
	statusLogRepo       *repository.StatusLogRepository
	notificationService *NotificationService
	httpClient          *http.Client
	publisher           StatusPublisher
	// checks holds per-service check settings (personal fork); nil turns them off
	checks ServiceCheckStore
}

// SetStatusPublisher sets where health check results are pushed
func (h *HealthCheckService) SetStatusPublisher(p StatusPublisher) {
	h.publisher = p
}

// isPrivateIP checks if an IP address is in a private/local range
func isPrivateIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() {
		return true
	}
	return false
}

// isLocalURL checks if a URL points to a local/private network address
// Optimized with DNS caching and fast-path IP checking
func isLocalURL(urlStr string) bool {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return false
	}

	host := parsedURL.Hostname()

	// Fast path 1: Check if host is a raw IP address
	if ip := net.ParseIP(host); ip != nil {
		return isPrivateIP(ip)
	}

	// Fast path 2: Check for common local hostnames
	switch host {
	case "localhost":
		return true
	}

	// Fast path 3: Check for .local domains (mDNS/Bonjour)
	// These are ALWAYS local and should skip TLS verification
	if len(host) > 6 && host[len(host)-6:] == ".local" {
		return true
	}

	// Check cache before DNS lookup
	dnsCacheMu.RLock()
	if cached, ok := dnsCache[host]; ok && time.Now().Before(cached.expireAt) {
		dnsCacheMu.RUnlock()
		return cached.isLocal
	}
	dnsCacheMu.RUnlock()

	// Slow path: DNS lookup (only for hostnames that aren't IPs or .local)
	// Use a context with timeout to prevent hanging on slow DNS
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	resolver := &net.Resolver{
		PreferGo: false, // Use system resolver for mDNS support
	}

	ips, err := resolver.LookupIP(ctx, "ip", host)
	if err != nil {
		// DNS lookup failed - assume external for safety
		return false
	}

	// SECURITY: ALL resolved IPs must be private to skip TLS verification
	// If any IP is public, we must verify certificates
	isLocal := len(ips) > 0
	for _, ip := range ips {
		if !isPrivateIP(ip) {
			isLocal = false
			break
		}
	}

	// Cache the result
	dnsCacheMu.Lock()
	dnsCache[host] = dnsCacheEntry{
		isLocal:  isLocal,
		expireAt: time.Now().Add(dnsCacheTTL),
	}
	dnsCacheMu.Unlock()

	return isLocal
}

// customTransport creates a transport that skips TLS verification only for local IPs
type customTransport struct {
	baseTransport *http.Transport
}

func (t *customTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Check if this is a local URL
	isLocal := isLocalURL(req.URL.String())

	// Clone the base transport for this request
	transport := t.baseTransport.Clone()

	// Clone the TLS config to prevent data races on InsecureSkipVerify
	if transport.TLSClientConfig != nil {
		tlsConfig := transport.TLSClientConfig.Clone()
		tlsConfig.InsecureSkipVerify = isLocal
		transport.TLSClientConfig = tlsConfig
	} else {
		transport.TLSClientConfig = &tls.Config{
			MinVersion:         tls.VersionTLS12, // Require TLS 1.2 or higher
			InsecureSkipVerify: isLocal,
		}
	}

	return transport.RoundTrip(req)
}

// customDialContext wraps net.Dialer to handle .local domain resolution
func customDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	// Extract host and port from addr (format: "hostname:port")
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	// For .local domains, try mDNS-aware resolution with longer timeout
	if len(host) > 6 && host[len(host)-6:] == ".local" {
		// Use system's native resolver (uses cgo, supports mDNS on macOS/Linux)
		// PreferGo: false means use the system resolver which handles mDNS
		resolver := &net.Resolver{
			PreferGo: false, // Use system resolver for mDNS support
		}

		// Give mDNS more time to respond (5 seconds)
		lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		ips, lookupErr := resolver.LookupIP(lookupCtx, "ip", host)
		if lookupErr == nil && len(ips) > 0 {
			// Prefer IPv4 addresses over IPv6 link-local addresses
			// Link-local IPv6 (fe80::) requires zone identifiers which are problematic
			var selectedIP net.IP
			for _, ip := range ips {
				// Prefer IPv4
				if ip.To4() != nil {
					selectedIP = ip
					break
				}
				// Skip IPv6 link-local addresses (fe80::/10)
				if ip.To16() != nil && !ip.IsLinkLocalUnicast() {
					selectedIP = ip
				}
			}

			// Fallback to first IP if no IPv4/global IPv6 found
			if selectedIP == nil {
				selectedIP = ips[0]
			}

			addr = net.JoinHostPort(selectedIP.String(), port)
		} else {
			// mDNS lookup failed - return error so health check fails gracefully
			return nil, fmt.Errorf("cannot resolve .local domain %s: %w (mDNS may not be available)", host, lookupErr)
		}
	}

	// Use standard dialer for connection
	// Private addresses are fine (homelab), cloud metadata endpoints are not
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   utils.BlockedIPControl,
	}

	return dialer.DialContext(ctx, network, addr)
}

// NewHealthCheckService creates a new health check service
func NewHealthCheckService(serviceRepo repository.ServiceRepositoryInterface, statusLogRepo *repository.StatusLogRepository, notificationService *NotificationService, timeout time.Duration) *HealthCheckService {
	baseTransport := &http.Transport{
		DialContext: customDialContext, // Use custom dialer for .local domain support
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12, // Require TLS 1.2 or higher
			InsecureSkipVerify: false,            // Default: verify certificates
		},
		// Connection pooling settings
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		// Disable HTTP/2 for better compatibility with local services
		ForceAttemptHTTP2: false,
	}

	return &HealthCheckService{
		serviceRepo:         serviceRepo,
		statusLogRepo:       statusLogRepo,
		notificationService: notificationService,
		httpClient: &http.Client{
			Timeout: timeout,
			Transport: &customTransport{
				baseTransport: baseTransport,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				// Don't follow redirects - consider them successful
				return http.ErrUseLastResponse
			},
		},
	}
}

// performCheck executes a single HTTP health check without side effects
func (h *HealthCheckService) performCheck(ctx context.Context, service *models.Service) checkResult {
	// Personal fork: a service may have a TCP or DNS check and its own status codes
	settings := h.checkSettings(ctx, service.ID)
	if result, handled := h.performOwnCheck(ctx, settings); handled {
		return result
	}

	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, service.URL, nil)
	if err != nil {
		errorMsg := utils.WithoutURL(err).Error()
		return checkResult{status: models.StatusOffline, errorMessage: &errorMsg}
	}

	req.Header.Set("User-Agent", "Nimbus-HealthCheck/1.0")

	resp, err := h.httpClient.Do(req)
	responseTime := int(time.Since(start).Milliseconds())

	if err != nil {
		errorMsg := utils.WithoutURL(err).Error()
		return checkResult{status: models.StatusOffline, responseTime: &responseTime, errorMessage: &errorMsg}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes)) // Drain body (capped) to enable connection reuse

	certExpiresAt := peerCertExpiry(resp)
	if statusAccepted(settings, resp.StatusCode) {
		return checkResult{status: models.StatusOnline, responseTime: &responseTime, certExpiresAt: certExpiresAt}
	}

	errorMsg := fmt.Sprintf("HTTP %d", resp.StatusCode)
	return checkResult{status: models.StatusOffline, responseTime: &responseTime, errorMessage: &errorMsg, certExpiresAt: certExpiresAt}
}

// CheckService performs a single health check on a service and updates its status
func (h *HealthCheckService) CheckService(ctx context.Context, service *models.Service) error {
	if !service.MonitoringEnabled {
		return nil
	}

	result := h.performCheck(ctx, service)
	h.markChecked(service.ID, result)
	if err := h.updateStatus(ctx, service.ID, result.status, result.responseTime, result.errorMessage); err != nil {
		return err
	}
	if h.publisher != nil {
		h.publisher.PublishServiceStatus(service.UserID, service.ID, result.status, result.responseTime)
	}
	return nil
}

// CheckAllServices checks all services for a specific user
func (h *HealthCheckService) CheckAllServices(ctx context.Context, userID string) error {
	services, err := h.serviceRepo.GetAllByUserID(ctx, userID)
	if err != nil {
		return fmt.Errorf("failed to fetch services: %w", err)
	}

	// Check each service sequentially
	for _, service := range services {
		// Skip services with monitoring disabled
		if !service.MonitoringEnabled {
			continue
		}

		// Check if context was cancelled
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if err := h.CheckService(ctx, service); err != nil {
			// Log error but continue checking other services
			log.Printf("Failed to check service %s (%s): %v", service.Name, service.ID, err)
		}
	}

	return nil
}

// CheckAllServicesForAllUsers checks all services across all users
func (h *HealthCheckService) CheckAllServicesForAllUsers(ctx context.Context) error {
	// This will be implemented when we need to check services for all users
	// For now, services are checked per-user
	// TODO: Add method to get all services across all users
	return fmt.Errorf("not implemented yet - check services per user")
}

// updateStatus is a helper to update service status and response time, and create a status log entry
// Uses a background context to ensure status updates persist even if the check request is cancelled
func (h *HealthCheckService) updateStatus(ctx context.Context, serviceID, status string, responseTime *int, errorMessage *string) error {
	// Create independent context with timeout for DB update
	// This ensures status is saved even if the HTTP check context is cancelled
	updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Fetch current service to get old status for notification comparison
	var oldStatus string
	var service *models.Service
	if h.notificationService != nil {
		var err error
		service, err = h.serviceRepo.GetByID(updateCtx, serviceID)
		if err == nil {
			oldStatus = service.Status
		}
	}

	// Update the service's current status
	if err := h.serviceRepo.UpdateStatusWithResponseTime(updateCtx, serviceID, status, responseTime); err != nil {
		return err
	}

	// Create status log entry if statusLogRepo is available
	if h.statusLogRepo != nil {
		statusLog := &models.StatusLog{
			ServiceID:    serviceID,
			Status:       status,
			ResponseTime: responseTime,
			ErrorMessage: errorMessage,
			CheckedAt:    time.Now(),
		}

		// Log creation errors but don't fail the health check
		if err := h.statusLogRepo.Create(updateCtx, statusLog); err != nil {
			log.Printf("Failed to create status log for service %s: %v", serviceID, err)
		}
	}

	// Send notification if status changed
	if h.notificationService != nil && service != nil && oldStatus != status {
		event := NotificationEvent{
			ServiceID:   serviceID,
			ServiceName: service.Name,
			ServiceURL:  service.URL,
			OldStatus:   oldStatus,
			NewStatus:   status,
			UserID:      service.UserID,
			Timestamp:   time.Now(),
			ErrorMsg:    errorMessage,
		}
		// Run notification asynchronously to avoid blocking health checks
		go h.notificationService.NotifyStatusChange(context.Background(), event)
	}

	return nil
}
