package services

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/nimbus/backend/internal/models"
	"github.com/stretchr/testify/assert"
	"golang.org/x/oauth2"
)

func TestOAuthService_StateToken_RememberMe(t *testing.T) {
	// Create a minimal OAuth service with just the state secret
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}

	tests := []struct {
		name       string
		rememberMe bool
	}{
		{
			name:       "State token with remember_me=true",
			rememberMe: true,
		},
		{
			name:       "State token with remember_me=false",
			rememberMe: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Generate state token
			token, err := service.generateStateToken(models.ProviderGoogle, "/dashboard", tt.rememberMe, "nonce", "")
			assert.NoError(t, err)
			assert.NotEmpty(t, token)

			// Extract remember_me from token
			extracted := service.GetRememberMeFromState(token)
			assert.Equal(t, tt.rememberMe, extracted)
		})
	}
}

func TestOAuthService_GetRememberMeFromState_InvalidToken(t *testing.T) {
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}

	tests := []struct {
		name     string
		token    string
		expected bool
	}{
		{
			name:     "Empty token",
			token:    "",
			expected: false,
		},
		{
			name:     "Invalid token format",
			token:    "not-a-valid-jwt-token",
			expected: false,
		},
		{
			name:     "Token with wrong secret",
			token:    "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJyZW1lbWJlcl9tZSI6dHJ1ZX0.invalid",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := service.GetRememberMeFromState(tt.token)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestOAuthService_GetRememberMeFromState_DifferentSecret(t *testing.T) {
	// Create two services with different secrets
	service1 := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "secret-one-for-testing-32chars!",
	}
	service2 := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "secret-two-for-testing-32chars!",
	}

	// Generate token with service1
	token, err := service1.generateStateToken(models.ProviderGoogle, "/dashboard", true, "nonce", "")
	assert.NoError(t, err)

	// Verify service1 can read it
	assert.True(t, service1.GetRememberMeFromState(token))

	// Verify service2 cannot read it (wrong secret)
	assert.False(t, service2.GetRememberMeFromState(token))
}

func TestOAuthService_StateToken_PreservesOtherClaims(t *testing.T) {
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}

	// Generate token and validate it still works for state validation
	token, err := service.generateStateToken(models.ProviderGitHub, "/settings", true, "nonce", "")
	assert.NoError(t, err)

	// State validation should still pass
	err = service.validateStateToken(token, models.ProviderGitHub, "nonce")
	assert.NoError(t, err)

	// Wrong provider should fail
	err = service.validateStateToken(token, models.ProviderGoogle, "nonce")
	assert.Error(t, err)
}

// The state only counts in the browser that started the flow: an attacker's
// own callback link, opened by someone else, must not sign that person in.
func TestOAuthService_StateToken_BoundToBrowser(t *testing.T) {
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}
	token, err := service.generateStateToken(models.ProviderGoogle, "/dashboard", false, "browser-a", "")
	assert.NoError(t, err)

	assert.NoError(t, service.validateStateToken(token, models.ProviderGoogle, "browser-a"))
	assert.ErrorIs(t, service.validateStateToken(token, models.ProviderGoogle, "browser-b"), ErrInvalidState)
	assert.ErrorIs(t, service.validateStateToken(token, models.ProviderGoogle, ""), ErrInvalidState, "no cookie")

	// A state from before the nonce existed has none, and no cookie matches that
	old, err := service.generateStateToken(models.ProviderGoogle, "/dashboard", false, "", "")
	assert.NoError(t, err)
	assert.ErrorIs(t, service.validateStateToken(old, models.ProviderGoogle, ""), ErrInvalidState)
}

func TestOAuthService_StateToken_Expired(t *testing.T) {
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}
	expired, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"provider": "google",
		"nonce":    "nonce",
		"exp":      time.Now().Add(-time.Minute).Unix(),
	}).SignedString([]byte(service.stateSecret))
	assert.NoError(t, err)

	assert.ErrorIs(t, service.validateStateToken(expired, models.ProviderGoogle, "nonce"), ErrExpiredState)

	// Who was connecting stays readable, so the callback can send them back to
	// their profile page; a state signed by someone else does not
	expiredLink, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"provider":     "google",
		"link_user_id": "user-1",
		"exp":          time.Now().Add(-time.Minute).Unix(),
	}).SignedString([]byte(service.stateSecret))
	assert.NoError(t, err)
	assert.Equal(t, "user-1", service.GetLinkUserFromState(expiredLink))

	forged, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"provider":     "google",
		"link_user_id": "user-1",
	}).SignedString([]byte("another-secret-key-for-testing-32"))
	assert.NoError(t, err)
	assert.Equal(t, "", service.GetLinkUserFromState(forged))
}

func TestOAuthService_StateToken_LinkUser(t *testing.T) {
	service := &OAuthService{
		configs:     make(map[models.OAuthProvider]*oauth2.Config),
		stateSecret: "test-secret-key-for-testing-32ch",
	}

	link, err := service.generateStateToken(models.ProviderGoogle, "/settings/profile", false, "nonce", "user-1")
	assert.NoError(t, err)
	assert.Equal(t, "user-1", service.GetLinkUserFromState(link))

	signIn, err := service.generateStateToken(models.ProviderGoogle, "/dashboard", false, "nonce", "")
	assert.NoError(t, err)
	assert.Equal(t, "", service.GetLinkUserFromState(signIn))
	assert.Equal(t, "", service.GetLinkUserFromState("not-a-token"))

	// The state secret falls back to JWT_SECRET, and a session token is a JWT
	// with user_id: the state must never carry that claim.
	claims, err := service.stateClaims(link)
	assert.NoError(t, err)
	assert.NotContains(t, claims, "user_id")
}
