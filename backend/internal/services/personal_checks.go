package services

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/utils"
)

// Personal fork: per-service check settings (docs/PERSONAL.md). The health
// check service works as upstream wrote it until SetCheckStore is called.

// ServiceCheckStore is what the health checks read and write of a
// service's own check settings
type ServiceCheckStore interface {
	// Get returns nil when the service has no settings of its own
	Get(ctx context.Context, serviceID string) (*models.ServiceCheck, error)
	MarkChecked(ctx context.Context, serviceID string, at time.Time, certExpiresAt *time.Time, keepCert bool) error
}

// defaultOwnCheckTimeout bounds a TCP or DNS check when the HTTP client has no timeout
const defaultOwnCheckTimeout = 10 * time.Second

// SetCheckStore turns on per-service check types, intervals, accepted
// status codes, maintenance windows and the certificate expiry record
func (h *HealthCheckService) SetCheckStore(store ServiceCheckStore) {
	h.checks = store
}

// checkSettings returns a service's own settings; nil means the defaults
func (h *HealthCheckService) checkSettings(ctx context.Context, serviceID string) *models.ServiceCheck {
	if h.checks == nil {
		return nil
	}
	settings, err := h.checks.Get(ctx, serviceID)
	if err != nil {
		log.Printf("Failed to load check settings of service %s, using the defaults: %v", serviceID, err)
		return nil
	}
	return settings
}

// CheckServiceIfDue is CheckService for the periodic monitor: it leaves out
// a service in maintenance, and one whose own interval has not passed yet.
// A check a user asks for goes through CheckService and always runs.
func (h *HealthCheckService) CheckServiceIfDue(ctx context.Context, service *models.Service) error {
	if !h.checkSettings(ctx, service.ID).Due(time.Now()) {
		return nil
	}
	return h.CheckService(ctx, service)
}

// performOwnCheck runs a TCP or DNS check. handled is false for a service
// that gets the HTTP check.
func (h *HealthCheckService) performOwnCheck(ctx context.Context, settings *models.ServiceCheck) (result checkResult, handled bool) {
	if settings == nil {
		return checkResult{}, false
	}
	var probe func(context.Context, string) error
	switch settings.CheckType {
	case models.CheckTypeTCP:
		probe = probeTCP
	case models.CheckTypeDNS:
		probe = probeDNS
	default:
		return checkResult{}, false
	}

	timeout := defaultOwnCheckTimeout
	if h.httpClient != nil && h.httpClient.Timeout > 0 {
		timeout = h.httpClient.Timeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	err := probe(probeCtx, settings.CheckTarget)
	responseTime := int(time.Since(start).Milliseconds())
	if err != nil {
		errorMsg := utils.WithoutURL(err).Error()
		return checkResult{status: models.StatusOffline, responseTime: &responseTime, errorMessage: &errorMsg}, true
	}
	return checkResult{status: models.StatusOnline, responseTime: &responseTime}, true
}

// probeTCP succeeds when the port accepts a connection
func probeTCP(ctx context.Context, target string) error {
	if err := models.ValidateTCPTarget(target); err != nil {
		return err
	}
	conn, err := customDialContext(ctx, "tcp", target)
	if err != nil {
		return err
	}
	return conn.Close()
}

// probeDNS succeeds when the server in the target (name@server) answers
// the name with at least one address
func probeDNS(ctx context.Context, target string) error {
	name, server, err := models.SplitDNSTarget(target)
	if err != nil {
		return err
	}
	resolver := &net.Resolver{
		PreferGo: true,
		// Ask the server of the target, whatever the system would ask
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return customDialContext(ctx, network, server)
		},
	}
	addresses, err := resolver.LookupHost(ctx, name)
	if err != nil {
		return err
	}
	if len(addresses) == 0 {
		return errors.New("the server gave no address for the name")
	}
	return nil
}

// statusAccepted reports whether an HTTP status counts as online for a
// service: its own list of codes, or 200 to 399
func statusAccepted(settings *models.ServiceCheck, code int) bool {
	if settings == nil || settings.AcceptedCodes == "" {
		return models.StatusAccepted(nil, code)
	}
	ranges, err := models.ParseAcceptedCodes(settings.AcceptedCodes)
	if err != nil {
		// Saved lists are validated; one that is not falls back to the default
		return models.StatusAccepted(nil, code)
	}
	return models.StatusAccepted(ranges, code)
}

// peerCertExpiry is when the certificate the server showed ends, nil for
// plain HTTP
func peerCertExpiry(resp *http.Response) *time.Time {
	if resp == nil || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return nil
	}
	notAfter := resp.TLS.PeerCertificates[0].NotAfter
	return &notAfter
}

// markChecked records the check, on its own context so it is kept when
// the request that asked for the check is gone
func (h *HealthCheckService) markChecked(serviceID string, result checkResult) {
	if h.checks == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// A check that failed before the server showed a certificate (it timed
	// out, or the certificate was refused because it has ended) says
	// nothing about it: the date already recorded stays
	keepCert := result.certExpiresAt == nil && result.status != models.StatusOnline
	if err := h.checks.MarkChecked(ctx, serviceID, time.Now(), result.certExpiresAt, keepCert); err != nil {
		log.Printf("Failed to record the check of service %s: %v", serviceID, err)
	}
}
