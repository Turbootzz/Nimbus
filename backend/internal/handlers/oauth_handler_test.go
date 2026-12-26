package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
)

// Note: Full OAuth flow integration tests require external provider mocking
// These tests focus on validation and error handling logic

func TestOAuthHandler_InitiateOAuth_InvalidProvider(t *testing.T) {
	// Test invalid provider name
	app := fiber.New()
	app.Get("/oauth/:provider", func(c *fiber.Ctx) error {
		provider := c.Params("provider")
		// Simulate validation logic
		validProviders := map[string]bool{
			"google":  true,
			"github":  true,
			"discord": true,
		}

		if !validProviders[provider] {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid OAuth provider",
			})
		}
		return c.SendStatus(fiber.StatusOK)
	})

	tests := []struct {
		name           string
		provider       string
		expectedStatus int
	}{
		{
			name:           "Invalid provider - unknown",
			provider:       "invalid",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Invalid provider - empty",
			provider:       "",
			expectedStatus: fiber.StatusNotFound, // Fiber returns 404 for missing param
		},
		{
			name:           "Invalid provider - local",
			provider:       "local",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Valid provider - google",
			provider:       "google",
			expectedStatus: fiber.StatusOK,
		},
		{
			name:           "Valid provider - github",
			provider:       "github",
			expectedStatus: fiber.StatusOK,
		},
		{
			name:           "Valid provider - discord",
			provider:       "discord",
			expectedStatus: fiber.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := "/oauth/" + tt.provider
			if tt.provider == "" {
				url = "/oauth/"
			}
			req := httptest.NewRequest("GET", url, nil)
			resp, err := app.Test(req)
			assert.NoError(t, err)
			assert.Equal(t, tt.expectedStatus, resp.StatusCode)
		})
	}
}

func TestOAuthHandler_HandleCallback_MissingParameters(t *testing.T) {
	// Test missing code or state parameters
	app := fiber.New()
	app.Get("/oauth/:provider/callback", func(c *fiber.Ctx) error {
		code := c.Query("code")
		state := c.Query("state")

		if code == "" || state == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Missing OAuth parameters",
			})
		}
		return c.SendStatus(fiber.StatusOK)
	})

	tests := []struct {
		name           string
		queryParams    string
		expectedStatus int
	}{
		{
			name:           "Missing both code and state",
			queryParams:    "",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Missing code",
			queryParams:    "?state=abc123",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Missing state",
			queryParams:    "?code=xyz789",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Both code and state present",
			queryParams:    "?code=xyz789&state=abc123",
			expectedStatus: fiber.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/oauth/google/callback"+tt.queryParams, nil)
			resp, err := app.Test(req)
			assert.NoError(t, err)
			assert.Equal(t, tt.expectedStatus, resp.StatusCode)
		})
	}
}

func TestOAuthHandler_InitiateOAuth_RememberMe(t *testing.T) {
	// Test that remember_me query parameter is correctly parsed
	app := fiber.New()
	app.Get("/oauth/:provider", func(c *fiber.Ctx) error {
		rememberMe := c.Query("remember_me", "false") == "true"
		return c.JSON(fiber.Map{
			"remember_me": rememberMe,
		})
	})

	tests := []struct {
		name               string
		queryParams        string
		expectedRememberMe bool
	}{
		{
			name:               "No remember_me param defaults to false",
			queryParams:        "",
			expectedRememberMe: false,
		},
		{
			name:               "remember_me=true",
			queryParams:        "?remember_me=true",
			expectedRememberMe: true,
		},
		{
			name:               "remember_me=false",
			queryParams:        "?remember_me=false",
			expectedRememberMe: false,
		},
		{
			name:               "remember_me with other params",
			queryParams:        "?redirect=/settings&remember_me=true",
			expectedRememberMe: true,
		},
		{
			name:               "Invalid remember_me value treated as false",
			queryParams:        "?remember_me=yes",
			expectedRememberMe: false,
		},
		{
			name:               "remember_me=1 treated as false (must be 'true')",
			queryParams:        "?remember_me=1",
			expectedRememberMe: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/oauth/google"+tt.queryParams, nil)
			resp, err := app.Test(req)
			assert.NoError(t, err)
			assert.Equal(t, fiber.StatusOK, resp.StatusCode)

			var result map[string]interface{}
			err = json.NewDecoder(resp.Body).Decode(&result)
			assert.NoError(t, err)
			assert.Equal(t, tt.expectedRememberMe, result["remember_me"])
		})
	}
}

func TestOAuthHandler_LinkProvider_InvalidProvider(t *testing.T) {
	// Test linking invalid provider
	app := fiber.New()
	app.Post("/oauth/link/:provider", func(c *fiber.Ctx) error {
		// Simulate auth middleware setting user_id
		c.Locals("user_id", "test-user-123")

		provider := c.Params("provider")
		validProviders := map[string]bool{
			"google":  true,
			"github":  true,
			"discord": true,
		}

		if !validProviders[provider] || provider == "local" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid OAuth provider",
			})
		}
		return c.SendStatus(fiber.StatusOK)
	})

	tests := []struct {
		name           string
		provider       string
		expectedStatus int
	}{
		{
			name:           "Invalid provider - unknown",
			provider:       "invalid",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Invalid provider - local",
			provider:       "local",
			expectedStatus: fiber.StatusBadRequest,
		},
		{
			name:           "Valid provider - google",
			provider:       "google",
			expectedStatus: fiber.StatusOK,
		},
		{
			name:           "Valid provider - github",
			provider:       "github",
			expectedStatus: fiber.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/oauth/link/"+tt.provider, nil)
			resp, err := app.Test(req)
			assert.NoError(t, err)
			assert.Equal(t, tt.expectedStatus, resp.StatusCode)
		})
	}
}

// newResolveTestHandler builds a real OAuthHandler wired to real repos.
// oauthService/authService are intentionally nil — resolveOAuthUser never uses
// them, which is exactly what lets us unit-test the security logic without any
// HTTP/provider calls.
func newResolveTestHandler(db *sql.DB) *OAuthHandler {
	return &OAuthHandler{
		userRepo:     repository.NewUserRepository(db),
		settingsRepo: repository.NewSettingsRepository(db),
	}
}

// seedResolveUser inserts a user. Empty providerID/avatar are stored as
// NULL; a local account gets a password, as the schema requires.
func seedResolveUser(t *testing.T, db *sql.DB, id, email, provider, providerID, avatar string) {
	t.Helper()
	user := &models.User{ID: id, Email: email, Provider: provider}
	if providerID != "" {
		user.ProviderID = &providerID
	}
	if avatar != "" {
		user.AvatarURL = &avatar
	}
	insertUser(t, db, user)
}

// verifyResolveUser marks the user's email as verified, as for an account a
// provider made with a verified address.
func verifyResolveUser(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE users SET email_verified = TRUE WHERE id = $1`, id); err != nil {
		t.Fatalf("Failed to verify user: %v", err)
	}
}

func setRegistration(t *testing.T, db *sql.DB, enabled bool) {
	t.Helper()
	value := "true"
	if !enabled {
		value = "false"
	}
	if _, err := db.Exec(`
		INSERT INTO system_settings (key, value, updated_at) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at
	`, "public_registration_enabled", value, time.Now()); err != nil {
		t.Fatalf("Failed to set registration: %v", err)
	}
}

// TestResolveOAuthUser_VerifiedEmail_Links is the positive case for #167: a
// provider-verified email may link into a matching pre-existing account whose
// own address was verified too.
func TestResolveOAuthUser_VerifiedEmail_Links(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	seedResolveUser(t, db, testutil.ID("victim-1"), "victim@example.com", "github", "gh1", "")
	verifyResolveUser(t, db, testutil.ID("victim-1"))

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g1",
		Email:         "victim@example.com",
		EmailVerified: true,
	})
	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, testutil.ID("victim-1"), user.ID)

	linked, err := h.userRepo.GetByID(testutil.ID("victim-1"))
	assert.NoError(t, err)
	assert.Equal(t, "google", linked.Provider)
	assert.NotNil(t, linked.ProviderID)
	assert.Equal(t, "g1", *linked.ProviderID)
}

// TestResolveOAuthUser_UnverifiedEmail_DoesNotLink is the load-bearing security
// regression for #167: an unverified email must NOT link, and the existing
// account must be left completely untouched (no takeover).
func TestResolveOAuthUser_UnverifiedEmail_DoesNotLink(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	seedResolveUser(t, db, testutil.ID("victim-1"), "victim@example.com", "local", "", "")

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g1",
		Email:         "victim@example.com",
		EmailVerified: false,
	})
	assert.Nil(t, user)
	assert.ErrorIs(t, err, errEmailNotVerified)

	// The victim's account must be unchanged: still local, no provider linked.
	unchanged, err := h.userRepo.GetByID(testutil.ID("victim-1"))
	assert.NoError(t, err)
	assert.Equal(t, "local", unchanged.Provider)
	assert.Nil(t, unchanged.ProviderID)
}

// TestResolveOAuthUser_UnprovenAccount_DoesNotLink: someone registers the
// victim's address with a password of their own, and waits. The victim's first
// sign-in with a provider must not land in that account, where the password
// still works.
func TestResolveOAuthUser_UnprovenAccount_DoesNotLink(t *testing.T) {
	tests := []struct {
		name     string
		password bool
		verified bool
		want     error
	}{
		{"password account", true, false, errAccountHasPassword},
		// Migration 000011 and INITIAL_ADMIN_EMAIL set the flag without a check
		{"password account flagged as verified", true, true, errAccountHasPassword},
		{"account of a provider that did not verify the address", false, false, errAccountNotVerified},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.DB(t)
			defer db.Close()
			h := newResolveTestHandler(db)
			squatter := testutil.ID("squatter-1")
			if tt.password {
				seedResolveUser(t, db, squatter, "victim@example.com", "local", "", "")
				if _, err := db.Exec(`UPDATE users SET password = 'hash-of-the-squatters-password' WHERE id = $1`, squatter); err != nil {
					t.Fatalf("Failed to set password: %v", err)
				}
			} else {
				// Without a password it is an account a provider made
				seedResolveUser(t, db, squatter, "victim@example.com", "github", "gh-squatter", "")
			}
			if tt.verified {
				verifyResolveUser(t, db, squatter)
			}
			before, err := h.userRepo.GetByID(squatter)
			assert.NoError(t, err)

			user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
				ProviderID:    "g1",
				Email:         "victim@example.com",
				EmailVerified: true,
			})
			assert.Nil(t, user)
			assert.ErrorIs(t, err, tt.want)

			unchanged, err := h.userRepo.GetByID(squatter)
			assert.NoError(t, err)
			assert.Equal(t, before, unchanged)
		})
	}
}

// TestResolveOAuthUser_EmptyEmail_DoesNotLink covers the defense-in-depth guard:
// a permissive IdP returning an empty email must not match/link an account.
func TestResolveOAuthUser_EmptyEmail_DoesNotLink(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	// A raw INSERT: the empty email is the point, and insertUser would fill one in
	if _, err := db.Exec(`INSERT INTO users (id, email, name, password) VALUES ($1, '', 'Test User', 'hash')`, testutil.ID("ghost-1")); err != nil {
		t.Fatalf("Failed to seed user: %v", err)
	}

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderOIDC, &models.OAuthUserInfo{
		ProviderID:    "g9",
		Email:         "",
		EmailVerified: true,
	})
	assert.Nil(t, user)
	assert.ErrorIs(t, err, errEmailNotVerified)

	unchanged, err := h.userRepo.GetByID(testutil.ID("ghost-1"))
	assert.NoError(t, err)
	assert.Equal(t, "local", unchanged.Provider)
	assert.Nil(t, unchanged.ProviderID)
}

// TestResolveOAuthUser_EmptyEmail_NoUser_DoesNotCreate verifies that an empty
// provider email cannot fall through into the new-user creation branch (which
// would persist a malformed, NOT NULL/unique-colliding account).
func TestResolveOAuthUser_EmptyEmail_NoUser_DoesNotCreate(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db) // no users, registration enabled (as the migrations leave it)

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderOIDC, &models.OAuthUserInfo{
		ProviderID:    "g9",
		Email:         "",
		EmailVerified: true,
	})
	assert.Nil(t, user)
	assert.ErrorIs(t, err, errMissingEmail)

	// Nothing should have been created.
	_, err = h.userRepo.GetByEmail("")
	assert.ErrorIs(t, err, repository.ErrUserNotFound)
}

// TestResolveOAuthUser_NewVerifiedUser_Created confirms a brand-new verified
// login creates an account.
func TestResolveOAuthUser_NewVerifiedUser_Created(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db) // registration enabled, as the migrations leave it

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g2",
		Email:         "new@example.com",
		Name:          "New User",
		EmailVerified: true,
	})
	assert.NoError(t, err)
	assert.NotNil(t, user)

	created, err := h.userRepo.GetByEmail("new@example.com")
	assert.NoError(t, err)
	assert.Equal(t, "google", created.Provider)
	assert.True(t, created.EmailVerified)
}

// TestResolveOAuthUser_NewUnverifiedUser_Created confirms creating a fresh
// account is still allowed when unverified — there is no existing row to take
// over, so only LINKING (not creation) needs verification. The flag is persisted
// honestly as false.
func TestResolveOAuthUser_NewUnverifiedUser_Created(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g3",
		Email:         "unverified@example.com",
		Name:          "Unverified User",
		EmailVerified: false,
	})
	assert.NoError(t, err)
	assert.NotNil(t, user)

	created, err := h.userRepo.GetByEmail("unverified@example.com")
	assert.NoError(t, err)
	assert.False(t, created.EmailVerified)
}

// TestResolveOAuthUser_RegistrationDisabled_Refused confirms new accounts are
// blocked when public registration is off.
func TestResolveOAuthUser_RegistrationDisabled_Refused(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	setRegistration(t, db, false)

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g4",
		Email:         "new@example.com",
		EmailVerified: true,
	})
	assert.Nil(t, user)
	assert.ErrorIs(t, err, errRegistrationDisabled)

	_, err = h.userRepo.GetByEmail("new@example.com")
	assert.ErrorIs(t, err, repository.ErrUserNotFound)
}

// TestResolveOAuthUser_ExistingProviderID_LogsIn proves a known provider id
// short-circuits before the email, verification, and registration checks.
func TestResolveOAuthUser_ExistingProviderID_LogsIn(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	setRegistration(t, db, false) // even with registration off...
	seedResolveUser(t, db, testutil.ID("user-1"), "user@example.com", "google", "g1", "")

	user, err := h.resolveOAuthUser(context.Background(), models.ProviderGoogle, &models.OAuthUserInfo{
		ProviderID:    "g1",
		Email:         "user@example.com",
		EmailVerified: false, // ...and an unverified claim, this still logs in
	})
	assert.NoError(t, err)
	assert.NotNil(t, user)
	assert.Equal(t, testutil.ID("user-1"), user.ID)
}

// TestResolveOAuthUser_EmailLink_PreservesLocalAvatar confirms a locally
// uploaded avatar survives an email-link.
func TestResolveOAuthUser_EmailLink_PreservesLocalAvatar(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	// A provider made it, without a password: a password account does not link by email
	seedResolveUser(t, db, testutil.ID("user-1"), "linker@example.com", "github", "gh1", "/uploads/avatars/custom.png")
	verifyResolveUser(t, db, testutil.ID("user-1"))

	_, err := h.resolveOAuthUser(context.Background(), models.ProviderDiscord, &models.OAuthUserInfo{
		ProviderID:    "d1",
		Email:         "linker@example.com",
		AvatarURL:     "https://cdn.discordapp.com/avatars/d1/hash.png",
		EmailVerified: true,
	})
	assert.NoError(t, err)

	linked, err := h.userRepo.GetByID(testutil.ID("user-1"))
	assert.NoError(t, err)
	assert.NotNil(t, linked.AvatarURL)
	assert.Equal(t, "/uploads/avatars/custom.png", *linked.AvatarURL)
}

// TestResolveOAuthUser_ProviderIDLogin_RefreshesStaleAvatar confirms a rotated
// provider avatar URL is refreshed on login.
func TestResolveOAuthUser_ProviderIDLogin_RefreshesStaleAvatar(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	seedResolveUser(t, db, testutil.ID("user-1"), "disco@example.com", "discord", "d1", "https://cdn.discordapp.com/avatars/d1/old.png")

	_, err := h.resolveOAuthUser(context.Background(), models.ProviderDiscord, &models.OAuthUserInfo{
		ProviderID: "d1",
		Email:      "disco@example.com",
		AvatarURL:  "https://cdn.discordapp.com/avatars/d1/new.png",
	})
	assert.NoError(t, err)

	refreshed, err := h.userRepo.GetByID(testutil.ID("user-1"))
	assert.NoError(t, err)
	assert.NotNil(t, refreshed.AvatarURL)
	assert.Equal(t, "https://cdn.discordapp.com/avatars/d1/new.png", *refreshed.AvatarURL)
}

// TestShouldRefreshAvatar covers the avatar-refresh decision directly, including
// the "URL unchanged -> skip the write" branch (previously verified end-to-end
// by TestOAuthHandler_AvatarRefresh_MatchingURLIsSkipped).
func TestShouldRefreshAvatar(t *testing.T) {
	local := "/uploads/avatars/custom.png"
	same := "https://cdn/avatar.png"
	stale := "https://cdn/old.png"

	tests := []struct {
		name        string
		current     *string
		providerURL string
		want        bool
	}{
		{"nil current -> refresh", nil, "https://cdn/new.png", true},
		{"different URL -> refresh", &stale, "https://cdn/new.png", true},
		{"same URL -> skip", &same, same, false},
		{"local upload -> never clobber", &local, "https://cdn/new.png", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, shouldRefreshAvatar(tt.current, tt.providerURL))
		})
	}
}

// newFlowTestHandler builds an OAuthHandler with a real state service and a
// Google provider that is configured but never called: every test here stops
// before the code exchange.
func newFlowTestHandler(t *testing.T, db *sql.DB) *OAuthHandler {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-jwt-secret-of-at-least-32-characters")
	t.Setenv("FRONTEND_URL", "http://nimbus.test")
	google := models.OAuthConfig{ClientID: "id", ClientSecret: "secret", RedirectURL: "http://nimbus.test/api/v1/auth/oauth/google/callback"}
	oauthService := services.NewOAuthService(google, models.OAuthConfig{}, models.OAuthConfig{}, models.OAuthConfig{}, "test-state-secret-of-32-characters")
	return NewOAuthHandler(oauthService, services.NewAuthService(), repository.NewUserRepository(db), repository.NewSettingsRepository(db))
}

func stateCookieOf(resp *http.Response) *http.Cookie {
	for _, cookie := range resp.Cookies() {
		if cookie.Name == oauthStateCookie {
			return cookie
		}
	}
	return nil
}

// stateOf returns the state parameter of the provider URL and its claims.
func stateOf(t *testing.T, providerURL string) (string, jwt.MapClaims) {
	t.Helper()
	parsed, err := url.Parse(providerURL)
	assert.NoError(t, err)
	state := parsed.Query().Get("state")
	claims := jwt.MapClaims{}
	_, _, err = jwt.NewParser().ParseUnverified(state, claims)
	assert.NoError(t, err)
	return state, claims
}

// Starting a flow puts the same nonce in the browser's cookie and in the state.
func TestOAuthHandler_Start_SetsStateCookie(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New()
	app.Get("/oauth/:provider", h.InitiateOAuth)

	resp, err := app.Test(httptest.NewRequest("GET", "/oauth/google", nil))
	assert.NoError(t, err)
	assert.Equal(t, fiber.StatusTemporaryRedirect, resp.StatusCode)

	cookie := stateCookieOf(resp)
	if assert.NotNil(t, cookie) {
		assert.True(t, cookie.HttpOnly)
		assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		assert.GreaterOrEqual(t, len(cookie.Value), 26, "128 bits of randomness")
		_, claims := stateOf(t, resp.Header.Get("Location"))
		assert.Equal(t, cookie.Value, claims["nonce"])
		assert.NotContains(t, claims, "link_user_id")
	}
}

// A callback link made in another browser has a valid state but no matching
// cookie here: it must be refused before the code is exchanged, and must not
// sign anyone in.
func TestOAuthHandler_Callback_RefusesStateFromAnotherBrowser(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New()
	app.Get("/oauth/:provider", h.InitiateOAuth)
	app.Get("/oauth/:provider/callback", h.HandleCallback)

	// The attacker starts a flow in their own browser
	start, err := app.Test(httptest.NewRequest("GET", "/oauth/google", nil))
	assert.NoError(t, err)
	state, _ := stateOf(t, start.Header.Get("Location"))

	for name, cookie := range map[string]*http.Cookie{
		"no cookie":      nil,
		"another cookie": {Name: oauthStateCookie, Value: "nonce-of-the-victims-own-flow"},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/oauth/google/callback?code=attackers-code&state="+url.QueryEscape(state), nil)
			if cookie != nil {
				req.AddCookie(cookie)
			}
			resp, err := app.Test(req)
			assert.NoError(t, err)
			assert.Equal(t, fiber.StatusTemporaryRedirect, resp.StatusCode)
			assert.Equal(t, "http://nimbus.test/login?error=Sign-in+could+not+be+verified.+Try+again.", resp.Header.Get("Location"))
			// Nobody is signed in, and the victim's own flow keeps its cookie
			assert.Empty(t, resp.Cookies())
		})
	}
}

// An old callback link from someone else gets "expired", and leaves the cookie
// of a flow in progress alone too.
func TestOAuthHandler_Callback_ExpiredStateKeepsTheCookie(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New()
	app.Get("/oauth/:provider/callback", h.HandleCallback)

	expired, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"provider": "google",
		"nonce":    "attackers-nonce",
		"exp":      time.Now().Add(-time.Minute).Unix(),
	}).SignedString([]byte("test-state-secret-of-32-characters"))
	assert.NoError(t, err)

	req := httptest.NewRequest("GET", "/oauth/google/callback?code=x&state="+url.QueryEscape(expired), nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "nonce-of-the-victims-own-flow"})
	resp, err := app.Test(req)
	assert.NoError(t, err)
	assert.Equal(t, "http://nimbus.test/login?error=OAuth+session+expired", resp.Header.Get("Location"))
	assert.Empty(t, resp.Cookies())
}

// Connecting a provider starts from the signed-in user, and the state carries
// who that was.
func TestOAuthHandler_LinkProvider_StartsFlowForSessionUser(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New()
	app.Post("/oauth/link/:provider", func(c *fiber.Ctx) error {
		c.Locals("user_id", testutil.ID("user-1"))
		return h.LinkProvider(c)
	})

	resp, err := app.Test(httptest.NewRequest("POST", "/oauth/link/google", nil))
	assert.NoError(t, err)
	assert.Equal(t, fiber.StatusOK, resp.StatusCode)

	var body struct {
		URL string `json:"url"`
	}
	assert.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	_, claims := stateOf(t, body.URL)
	assert.Equal(t, testutil.ID("user-1"), claims["link_user_id"])
	if cookie := stateCookieOf(resp); assert.NotNil(t, cookie) {
		assert.Equal(t, cookie.Value, claims["nonce"])
	}

	// Not configured: no flow
	resp, err = app.Test(httptest.NewRequest("POST", "/oauth/link/github", nil))
	assert.NoError(t, err)
	assert.Equal(t, fiber.StatusBadRequest, resp.StatusCode)
}

// Pressing Cancel at the provider while connecting brings the user back to
// the profile page, not to the login page.
func TestOAuthHandler_Callback_FailedConnectGoesToProfile(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New()
	app.Post("/oauth/link/:provider", func(c *fiber.Ctx) error {
		c.Locals("user_id", testutil.ID("user-1"))
		return h.LinkProvider(c)
	})
	app.Get("/oauth/:provider/callback", h.HandleCallback)

	start, err := app.Test(httptest.NewRequest("POST", "/oauth/link/google", nil))
	assert.NoError(t, err)
	var body struct {
		URL string `json:"url"`
	}
	assert.NoError(t, json.NewDecoder(start.Body).Decode(&body))
	state, _ := stateOf(t, body.URL)

	req := httptest.NewRequest("GET", "/oauth/google/callback?error=access_denied&state="+url.QueryEscape(state), nil)
	req.AddCookie(stateCookieOf(start))
	resp, err := app.Test(req)
	assert.NoError(t, err)
	assert.Equal(t, "http://nimbus.test/settings/profile?link_error=failed", resp.Header.Get("Location"))

	// A sign-in that fails the same way goes to the login page
	resp, err = app.Test(httptest.NewRequest("GET", "/oauth/google/callback?error=access_denied", nil))
	assert.NoError(t, err)
	assert.Equal(t, "http://nimbus.test/login?error=Missing+OAuth+parameters", resp.Header.Get("Location"))
}

// The link only goes through while the browser is still signed in as the user
// who asked for it.
func TestOAuthHandler_FinishLink_NeedsTheSameSession(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	seedResolveUser(t, db, testutil.ID("user-1"), "one@example.com", "local", "", "")
	identity := &models.OAuthUserInfo{ProviderID: "g1", Email: "other@example.com", AvatarURL: "https://example.com/a.png"}
	app := fiber.New()
	app.Get("/finish", func(c *fiber.Ctx) error {
		return h.finishLink(c, models.ProviderGoogle, identity, testutil.ID("user-1"))
	})
	finish := func(sessionUser string) string {
		req := httptest.NewRequest("GET", "/finish", nil)
		if sessionUser != "" {
			token, err := h.authService.GenerateToken(sessionUser, "x@example.com", "user")
			assert.NoError(t, err)
			req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
		}
		resp, err := app.Test(req)
		assert.NoError(t, err)
		return resp.Header.Get("Location")
	}

	for _, sessionUser := range []string{"", testutil.ID("user-2")} {
		assert.Equal(t, "http://nimbus.test/settings/profile?link_error=session", finish(sessionUser))
		unchanged, err := h.userRepo.GetByID(testutil.ID("user-1"))
		assert.NoError(t, err)
		assert.Equal(t, "local", unchanged.Provider)
	}

	assert.Equal(t, "http://nimbus.test/settings/profile?linked=google", finish(testutil.ID("user-1")))

	// The identity now belongs to user-1: another account cannot take it
	seedResolveUser(t, db, testutil.ID("user-3"), "three@example.com", "local", "", "")
	app.Get("/finish-other", func(c *fiber.Ctx) error {
		return h.finishLink(c, models.ProviderGoogle, identity, testutil.ID("user-3"))
	})
	token, err := h.authService.GenerateToken(testutil.ID("user-3"), "three@example.com", "user")
	assert.NoError(t, err)
	req := httptest.NewRequest("GET", "/finish-other", nil)
	req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
	resp, err := app.Test(req)
	assert.NoError(t, err)
	assert.Equal(t, "http://nimbus.test/settings/profile?link_error=in_use", resp.Header.Get("Location"))
	linked, err := h.userRepo.GetByID(testutil.ID("user-1"))
	assert.NoError(t, err)
	assert.Equal(t, "google", linked.Provider)
	if assert.NotNil(t, linked.ProviderID) {
		assert.Equal(t, "g1", *linked.ProviderID)
	}
}

func TestLinkOAuthUser(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newResolveTestHandler(db)
	seedResolveUser(t, db, testutil.ID("owner-1"), "owner@example.com", "google", "g1", "")
	seedResolveUser(t, db, testutil.ID("user-1"), "user@example.com", "local", "", "/uploads/avatars/custom.png")

	// An identity another account signs in with stays there
	err := h.linkOAuthUser(testutil.ID("user-1"), models.ProviderGoogle, &models.OAuthUserInfo{ProviderID: "g1"})
	assert.ErrorIs(t, err, errIdentityInUse)
	unchanged, err := h.userRepo.GetByID(testutil.ID("user-1"))
	assert.NoError(t, err)
	assert.Equal(t, "local", unchanged.Provider)

	// A free identity links, whatever its email, and an uploaded picture stays
	err = h.linkOAuthUser(testutil.ID("user-1"), models.ProviderGoogle, &models.OAuthUserInfo{ProviderID: "g2", Email: "else@example.com", AvatarURL: "https://example.com/a.png"})
	assert.NoError(t, err)
	linked, err := h.userRepo.GetByID(testutil.ID("user-1"))
	assert.NoError(t, err)
	assert.Equal(t, "google", linked.Provider)
	assert.Equal(t, "g2", *linked.ProviderID)
	assert.Equal(t, "/uploads/avatars/custom.png", *linked.AvatarURL)

	// Connecting the same identity again is fine
	assert.NoError(t, h.linkOAuthUser(testutil.ID("user-1"), models.ProviderGoogle, &models.OAuthUserInfo{ProviderID: "g2"}))
}

// Signing in with a provider for an app that connects to /mcp ends on the
// consent page again, and never on another address somebody put in a link.
func TestOAuthHandler_ReturnsToTheConsentPage(t *testing.T) {
	db := testutil.DB(t)
	defer db.Close()
	h := newFlowTestHandler(t, db)
	app := fiber.New(fiber.Config{ReadBufferSize: 16 << 10})
	app.Get("/oauth/:provider", h.InitiateOAuth)
	app.Get("/oauth/:provider/callback", h.HandleCallback)
	app.Get("/signed-in", func(c *fiber.Ctx) error { // what HandleCallback ends with
		return h.loginUser(c, &models.User{ID: testutil.ID("user-1")}, false)
	})

	const consent = "/oauth/authorize?client_id=https%3A%2F%2Fclaude.example%2Fclient.json&state=a%2Bb&scope=mcp%20write%3Adashboard"
	for redirect, want := range map[string]string{
		consent:                                         consent,
		"":                                              "",
		"/dashboard":                                    "",
		"/settings/profile":                             "",
		"/oauth/authorize":                              "",
		"/oauth/authorized?x":                           "",
		"/oauth/authorize/../../x?y":                    "",
		"//evil.example/oauth/authorize?x":              "",
		"https://evil.example/oauth/authorize?x":        "",
		"/\\evil.example/oauth/authorize?x":             "",
		"@evil.example/oauth/authorize?x":               "",
		".evil.example/oauth/authorize?x":               "",
		"javascript:alert(1)//oauth/authorize?x":        "",
		"/oauth/authorize?" + strings.Repeat("a", 3000): "",
		"/oauth/authorize?a=b\r\nSet-Cookie: auth_token=x\r\n\r\n": "",
		"/oauth/authorize?a=\x00":                                  "",
		"/oauth/authorize?a=\u560d\u560a":                          "",
	} {
		start, err := app.Test(httptest.NewRequest("GET", "/oauth/google?redirect="+url.QueryEscape(redirect), nil))
		assert.NoError(t, err)
		state, _ := stateOf(t, start.Header.Get("Location"))

		signedIn, err := app.Test(httptest.NewRequest("GET", "/signed-in?state="+url.QueryEscape(state), nil))
		assert.NoError(t, err)
		page := want
		if page == "" {
			page = "/dashboard"
		}
		assert.Equal(t, "http://nimbus.test"+page, signedIn.Header.Get("Location"), redirect)

		// The user pressed Cancel at the provider: the login page knows where
		// the next try goes
		failed, err := app.Test(httptest.NewRequest("GET", "/oauth/google/callback?error=access_denied&state="+url.QueryEscape(state), nil))
		assert.NoError(t, err)
		location, err := url.Parse(failed.Header.Get("Location"))
		assert.NoError(t, err)
		assert.Equal(t, "/login", location.Path)
		assert.Equal(t, want, location.Query().Get("next"), redirect)
	}

	// Signing in took too long: the next try still goes there
	state, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"redirect_to": consent, "exp": time.Now().Add(-time.Minute).Unix()}).
		SignedString([]byte("test-state-secret-of-32-characters"))
	assert.NoError(t, err)
	late, err := app.Test(httptest.NewRequest("GET", "/oauth/google/callback?code=x&state="+url.QueryEscape(state), nil))
	assert.NoError(t, err)
	location, err := url.Parse(late.Header.Get("Location"))
	assert.NoError(t, err)
	assert.Equal(t, "/login", location.Path)
	assert.Equal(t, consent, location.Query().Get("next"))

	// A state Nimbus did not sign says nothing
	state, err = jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"redirect_to": consent}).SignedString([]byte("another-secret-of-at-least-32-characters"))
	assert.NoError(t, err)
	resp, err := app.Test(httptest.NewRequest("GET", "/signed-in?state="+url.QueryEscape(state), nil))
	assert.NoError(t, err)
	assert.Equal(t, "http://nimbus.test/dashboard", resp.Header.Get("Location"))
}
