package services

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCheckStore keeps check settings in memory
type fakeCheckStore struct {
	mu       sync.Mutex
	settings map[string]*models.ServiceCheck
	marked   map[string]*time.Time // service -> certificate end of the last MarkChecked
	kept     map[string]bool       // service -> the last MarkChecked kept the recorded certificate
	checks   int
}

func newFakeCheckStore(settings map[string]*models.ServiceCheck) *fakeCheckStore {
	return &fakeCheckStore{settings: settings, marked: map[string]*time.Time{}, kept: map[string]bool{}}
}

func (f *fakeCheckStore) Get(_ context.Context, serviceID string) (*models.ServiceCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings[serviceID], nil
}

func (f *fakeCheckStore) MarkChecked(_ context.Context, serviceID string, _ time.Time, certExpiresAt *time.Time, keepCert bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marked[serviceID] = certExpiresAt
	f.kept[serviceID] = keepCert
	f.checks++
	return nil
}

func statusServer(t *testing.T, status int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	t.Cleanup(server.Close)
	return server
}

func TestPersonalChecks_AcceptedCodes(t *testing.T) {
	unauthorized := statusServer(t, http.StatusUnauthorized)
	redirect := statusServer(t, http.StatusFound)
	store := newFakeCheckStore(map[string]*models.ServiceCheck{
		"plex":    {CheckType: models.CheckTypeHTTP, AcceptedCodes: "200-399,401"},
		"strict":  {CheckType: models.CheckTypeHTTP, AcceptedCodes: "200-299"},
		"corrupt": {CheckType: models.CheckTypeHTTP, AcceptedCodes: "nonsense"},
	})
	health := NewHealthCheckService(&MockServiceRepository{}, nil, nil, 5*time.Second)
	ctx := context.Background()

	// Without a store, and without settings, a 401 is offline as upstream has it
	assert.Equal(t, models.StatusOffline, health.performCheck(ctx, &models.Service{ID: "plex", URL: unauthorized.URL}).status)
	health.SetCheckStore(store)
	assert.Equal(t, models.StatusOffline, health.performCheck(ctx, &models.Service{ID: "other", URL: unauthorized.URL}).status)

	// Its own list makes the 401 online
	assert.Equal(t, models.StatusOnline, health.performCheck(ctx, &models.Service{ID: "plex", URL: unauthorized.URL}).status)

	// A list replaces the default: a redirect no longer counts
	strict := health.performCheck(ctx, &models.Service{ID: "strict", URL: redirect.URL})
	assert.Equal(t, models.StatusOffline, strict.status)
	require.NotNil(t, strict.errorMessage)
	assert.Equal(t, "HTTP 302", *strict.errorMessage)

	// A list that can't be read falls back to the default
	assert.Equal(t, models.StatusOnline, health.performCheck(ctx, &models.Service{ID: "corrupt", URL: redirect.URL}).status)
}

func TestPersonalChecks_TCP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	open := listener.Addr().String()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	closedListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	closed := closedListener.Addr().String()
	closedListener.Close()
	t.Cleanup(func() { listener.Close() })

	store := newFakeCheckStore(map[string]*models.ServiceCheck{
		"open":   {CheckType: models.CheckTypeTCP, CheckTarget: open},
		"closed": {CheckType: models.CheckTypeTCP, CheckTarget: closed},
		"broken": {CheckType: models.CheckTypeTCP, CheckTarget: "no-port"},
	})
	health := NewHealthCheckService(&MockServiceRepository{}, nil, nil, 5*time.Second)
	health.SetCheckStore(store)
	ctx := context.Background()

	// The service URL plays no part in a TCP check
	result := health.performCheck(ctx, &models.Service{ID: "open", URL: "http://unused.invalid"})
	assert.Equal(t, models.StatusOnline, result.status)
	assert.NotNil(t, result.responseTime)
	assert.Nil(t, result.errorMessage)

	result = health.performCheck(ctx, &models.Service{ID: "closed", URL: "http://unused.invalid"})
	assert.Equal(t, models.StatusOffline, result.status)
	require.NotNil(t, result.errorMessage)
	assert.Contains(t, *result.errorMessage, "connection refused")

	result = health.performCheck(ctx, &models.Service{ID: "broken", URL: "http://unused.invalid"})
	assert.Equal(t, models.StatusOffline, result.status)
}

func TestPersonalChecks_DNSTargetIsValidated(t *testing.T) {
	assert.Error(t, probeDNS(context.Background(), "no-server"))
}

func TestPersonalChecks_IfDue(t *testing.T) {
	server := statusServer(t, http.StatusOK)
	now := time.Now()
	recent, future, past := now.Add(-time.Minute), now.Add(time.Hour), now.Add(-time.Hour)
	store := newFakeCheckStore(map[string]*models.ServiceCheck{
		"waiting":     {CheckType: models.CheckTypeHTTP, IntervalSeconds: 1800, LastCheckedAt: &recent},
		"due":         {CheckType: models.CheckTypeHTTP, IntervalSeconds: 1800, LastCheckedAt: &past},
		"maintenance": {CheckType: models.CheckTypeHTTP, MaintenanceUntil: &future},
	})
	repo := &MockServiceRepository{}
	health := NewHealthCheckService(repo, nil, nil, 5*time.Second)
	health.SetCheckStore(store)
	ctx := context.Background()
	service := func(id string) *models.Service {
		return &models.Service{ID: id, URL: server.URL, MonitoringEnabled: true}
	}

	// The monitor leaves these out
	for _, id := range []string{"waiting", "maintenance"} {
		require.NoError(t, health.CheckServiceIfDue(ctx, service(id)))
	}
	assert.Zero(t, store.checks)
	assert.False(t, repo.updateStatusWithResponseTimeCalled)

	// These run: its interval has passed, or it has no settings at all
	for _, id := range []string{"due", "plain"} {
		require.NoError(t, health.CheckServiceIfDue(ctx, service(id)))
	}
	assert.Equal(t, 2, store.checks)
	assert.True(t, repo.updateStatusWithResponseTimeCalled)

	// A check a user asks for runs whatever the interval or maintenance
	require.NoError(t, health.CheckService(ctx, service("maintenance")))
	assert.Equal(t, 3, store.checks)
	assert.Equal(t, "maintenance", repo.lastServiceID)
}

func TestPersonalChecks_CertificateExpiry(t *testing.T) {
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(tlsServer.Close)
	plain := statusServer(t, http.StatusOK)

	store := newFakeCheckStore(nil)
	health := NewHealthCheckService(&MockServiceRepository{}, nil, nil, 5*time.Second)
	health.SetCheckStore(store)
	ctx := context.Background()

	require.NoError(t, health.CheckService(ctx, &models.Service{ID: "tls", URL: tlsServer.URL, MonitoringEnabled: true}))
	require.NotNil(t, store.marked["tls"], "an HTTPS check records the end of the certificate")
	assert.True(t, store.marked["tls"].Equal(tlsServer.Certificate().NotAfter))

	require.NoError(t, health.CheckService(ctx, &models.Service{ID: "plain", URL: plain.URL, MonitoringEnabled: true}))
	expiry, checked := store.marked["plain"]
	assert.True(t, checked)
	assert.Nil(t, expiry, "plain HTTP has no certificate")
	assert.False(t, store.kept["plain"], "a check that worked replaces what was recorded")

	// The server is gone: the check fails before it sees a certificate,
	// which is no reason to forget the one recorded
	tlsServer.Close()
	require.NoError(t, health.CheckService(ctx, &models.Service{ID: "tls", URL: tlsServer.URL, MonitoringEnabled: true}))
	assert.True(t, store.kept["tls"])
}
