package mcpserver

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oauthToken connects an app to a user's account and returns its access token.
// Signing in itself is tested in internal/oauthserver.
func (s *mcpTestServer) oauthToken(t *testing.T, userID string, scopes ...string) string {
	t.Helper()
	repo := repository.NewOAuthGrantRepository(s.db)
	expires := time.Now().Add(time.Hour)
	code := models.OAuthToken{Hash: utils.HashAPIToken(userID + strings.Join(scopes, " ")), Kind: models.OAuthCode, ExpiresAt: expires}
	require.NoError(t, repo.CreateGrant(t.Context(), &models.OAuthGrant{
		UserID: userID, ClientID: "https://claude.example/client.json", ClientName: "Claude", Scopes: scopes,
	}, code))
	token := "nimoauth_at_" + code.Hash
	_, err := repo.Exchange(t.Context(), repository.OAuthExchange{
		Hash: code.Hash, Kind: code.Kind, Now: time.Now(),
		Check: func(*models.OAuthGrant, models.OAuthToken) error { return nil },
		Issue: []models.OAuthToken{{Hash: utils.HashAPIToken(token), Kind: models.OAuthAccessToken, ExpiresAt: expires}},
	})
	require.NoError(t, err)
	return token
}

func TestMCP_OAuthTokenOnlySeesItsOwner(t *testing.T) {
	server := newMCPTestServer(t)
	session := server.connect(t, server.oauthToken(t, bob, models.ScopeMCP, models.ScopeWriteDashboard))

	var services ServiceList
	call(t, session, "list_services", nil, &services)
	assert.Equal(t, []string{"Vaultwarden"}, names(services))
	assert.Contains(t, errorText(t, call(t, session, "get_service_status", map[string]any{"service": "svc-jellyfin"}, nil)), "no service")
}

// The limit counts per connected app: a new access token every hour does not
// start it again, and another app has its own.
func TestMCP_OAuthRateLimitIsPerConnection(t *testing.T) {
	server := newMCPTestServer(t)
	middleware.SetAPITokenRateLimit(1)
	t.Cleanup(func() { middleware.SetAPITokenRateLimit(middleware.DefaultAPITokenRateLimit) })

	first := server.oauthToken(t, alice, models.ScopeMCP)
	assert.Equal(t, http.StatusOK, server.post(t, "Bearer "+first).StatusCode)

	refreshed := first + "-refreshed"
	_, err := server.db.Exec(`INSERT INTO oauth_tokens (token_hash, grant_id, kind, expires_at)
		SELECT $1, grant_id, kind, expires_at FROM oauth_tokens WHERE token_hash = $2`, utils.HashAPIToken(refreshed), utils.HashAPIToken(first))
	require.NoError(t, err)
	assert.Equal(t, http.StatusTooManyRequests, server.post(t, "Bearer "+refreshed).StatusCode)

	other := server.oauthToken(t, alice, models.ScopeMCP, models.ScopeWriteDashboard)
	assert.Equal(t, http.StatusOK, server.post(t, "Bearer "+other).StatusCode)
}
