package handlers

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/utils"
)

type OAuthHandler struct {
	oauthService *services.OAuthService
	authService  *services.AuthService
	userRepo     *repository.UserRepository
	settingsRepo *repository.SettingsRepository
	cookieConfig utils.CookieConfig
}

func NewOAuthHandler(
	oauthService *services.OAuthService,
	authService *services.AuthService,
	userRepo *repository.UserRepository,
	settingsRepo *repository.SettingsRepository,
) *OAuthHandler {
	return &OAuthHandler{
		oauthService: oauthService,
		authService:  authService,
		userRepo:     userRepo,
		settingsRepo: settingsRepo,
		cookieConfig: utils.GetCookieConfig(),
	}
}

// InitiateOAuth starts the OAuth flow by redirecting to the provider
// GET /api/v1/auth/oauth/:provider
func (h *OAuthHandler) InitiateOAuth(c *fiber.Ctx) error {
	providerStr := c.Params("provider")
	provider := models.OAuthProvider(providerStr)

	// Validate provider
	if !provider.IsValid() || provider == models.ProviderLocal {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid OAuth provider",
		})
	}

	// Check if provider is configured
	if !h.oauthService.IsProviderConfigured(provider) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("OAuth provider '%s' is not configured", provider),
		})
	}

	// Get redirect URL (where to go after OAuth completes, see returnPath). It
	// goes to the provider and back in the state, so it can't be endless.
	redirectTo := c.Query("redirect", "/dashboard")
	if len(redirectTo) > maxReturnPath {
		redirectTo = "/dashboard"
	}

	// Get remember_me preference
	rememberMe := c.Query("remember_me", "false") == "true"

	// Generate authorization URL (includes rememberMe in state token)
	authURL, err := h.startOAuth(c, provider, redirectTo, rememberMe, "")
	if err != nil {
		log.Printf("Failed to generate OAuth URL: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to initiate OAuth flow",
		})
	}

	// Redirect to OAuth provider
	return c.Redirect(authURL, fiber.StatusTemporaryRedirect)
}

const maxReturnPath = 3000

// oauthStateCookie holds the nonce that ties an OAuth flow to the browser that
// started it.
const oauthStateCookie = "oauth_state"

func (h *OAuthHandler) stateCookie(value string, maxAge int) *fiber.Cookie {
	return &fiber.Cookie{
		Name:     oauthStateCookie,
		Value:    value,
		Path:     "/",
		Domain:   h.cookieConfig.Domain,
		HTTPOnly: true,
		Secure:   h.cookieConfig.Secure,
		SameSite: "Lax", // sent on the provider's redirect back, a top-level GET
		MaxAge:   maxAge,
	}
}

// startOAuth sets the state cookie and returns the provider URL to send the
// browser to. linkUserID is the signed-in user who connects the provider, ""
// for a sign-in.
func (h *OAuthHandler) startOAuth(c *fiber.Ctx, provider models.OAuthProvider, redirectTo string, rememberMe bool, linkUserID string) (string, error) {
	// ponytail: one cookie, so a second start in the same browser ends the
	// first flow. A cookie per flow if two tabs signing in at once matters.
	nonce := rand.Text()
	c.Cookie(h.stateCookie(nonce, 5*60)) // as long as the state token lives
	return h.oauthService.GetAuthURL(provider, redirectTo, rememberMe, nonce, linkUserID)
}

// Sentinel errors returned by resolveOAuthUser. HandleCallback maps each to a
// user-facing redirect message; the underlying error (if any) is logged at the
// failure site.
var (
	errEmailNotVerified     = errors.New("oauth email not verified")
	errAccountHasPassword   = errors.New("oauth existing account has a password")
	errAccountNotVerified   = errors.New("oauth existing account not verified")
	errIdentityInUse        = errors.New("oauth identity linked to another account")
	errMissingEmail         = errors.New("oauth missing email")
	errRegistrationDisabled = errors.New("oauth registration disabled")
	errLinkFailed           = errors.New("oauth link failed")
	errFetchFailed          = errors.New("oauth fetch user failed")
	errCreateFailed         = errors.New("oauth create user failed")
	errRegistrationCheck    = errors.New("oauth registration check failed")
	errLookupFailed         = errors.New("oauth user lookup failed")
)

// HandleCallback processes the OAuth callback from the provider
// GET /api/v1/auth/oauth/:provider/callback
func (h *OAuthHandler) HandleCallback(c *fiber.Ctx) error {
	providerStr := c.Params("provider")
	provider := models.OAuthProvider(providerStr)

	// Validate provider
	if !provider.IsValid() || provider == models.ProviderLocal {
		return h.redirectWithError(c, "Invalid OAuth provider")
	}

	// Get code and state from query params
	code := c.Query("code")
	state := c.Query("state")

	// A signed-in user connecting a provider goes back to the profile page,
	// also when the flow fails (they pressed Cancel at the provider)
	linkUserID := h.oauthService.GetLinkUserFromState(state)
	fail := func(message string) error {
		if linkUserID != "" {
			return h.redirectToProfile(c, "link_error", "failed")
		}
		return h.redirectWithError(c, message)
	}

	if code == "" || state == "" {
		return fail("Missing OAuth parameters")
	}

	// Extract remember_me preference from state token before validation
	rememberMe := h.oauthService.GetRememberMeFromState(state)

	// Exchange code for user info
	userInfo, err := h.oauthService.ExchangeCode(c.Context(), provider, code, state, c.Cookies(oauthStateCookie))
	// The nonce is good for one callback. A state that is not this browser's
	// leaves it alone, so a link from someone else cannot end a flow in
	// progress; with an expired state the cookie has run out too.
	if !errors.Is(err, services.ErrInvalidState) && !errors.Is(err, services.ErrExpiredState) {
		c.Cookie(h.stateCookie("", -1))
	}
	if err != nil {
		log.Printf("OAuth exchange failed: %v", err)
		if errors.Is(err, services.ErrInvalidState) {
			// Also what a flow started on another address than the redirect
			// URL's gets: the cookie is not there. The login page it lands on
			// is on the right address, so trying again works.
			return fail("Sign-in could not be verified. Try again.")
		}
		if errors.Is(err, services.ErrExpiredState) {
			return fail("OAuth session expired")
		}
		return fail("OAuth authentication failed")
	}

	if linkUserID != "" {
		return h.finishLink(c, provider, userInfo, linkUserID)
	}

	user, err := h.resolveOAuthUser(c.Context(), provider, userInfo)
	if err != nil {
		switch {
		case errors.Is(err, errEmailNotVerified):
			return h.redirectWithError(c, "Email not verified with provider; cannot link to an existing account")
		case errors.Is(err, errAccountHasPassword):
			return h.redirectWithError(c, "An account with this email already exists. Sign in to it with your password, then connect this provider under Settings → Profile.")
		case errors.Is(err, errAccountNotVerified):
			return h.redirectWithError(c, "An account with this email already exists, and its address was never verified. Ask an admin to connect it.")
		case errors.Is(err, errMissingEmail):
			return h.redirectWithError(c, "No email address provided by the identity provider")
		case errors.Is(err, errRegistrationDisabled):
			return h.redirectWithError(c, "Public registration is disabled")
		case errors.Is(err, errLinkFailed):
			return h.redirectWithError(c, "Failed to link account")
		case errors.Is(err, errFetchFailed):
			return h.redirectWithError(c, "Failed to fetch user")
		case errors.Is(err, errRegistrationCheck):
			return h.redirectWithError(c, "Failed to check registration status")
		case errors.Is(err, errLookupFailed):
			return h.redirectWithError(c, "Failed to look up account")
		default: // errCreateFailed and anything unexpected
			return h.redirectWithError(c, "Failed to create account")
		}
	}

	return h.loginUser(c, user, rememberMe)
}

// resolveOAuthUser maps a verified provider identity to a Nimbus user, creating
// one if appropriate. Performs NO HTTP/provider calls, so it is unit-testable
// against real in-memory repositories. Returns a sentinel error that
// HandleCallback maps to a user-facing redirect.
func (h *OAuthHandler) resolveOAuthUser(
	ctx context.Context,
	provider models.OAuthProvider,
	userInfo *models.OAuthUserInfo,
) (*models.User, error) {
	// 1. Already linked by provider id -> log in. Refresh the cached avatar URL
	//    (providers, Discord especially, rotate it) but preserve local uploads.
	existingUser, err := h.userRepo.GetByProviderID(string(provider), userInfo.ProviderID)
	if err == nil {
		if shouldRefreshAvatar(existingUser.AvatarURL, userInfo.AvatarURL) {
			if updateErr := h.userRepo.UpdateAvatar(existingUser.ID, &userInfo.AvatarURL); updateErr != nil {
				log.Printf("Failed to refresh avatar for user %s: %v", existingUser.ID, updateErr)
			}
		}
		return existingUser, nil
	}
	if !errors.Is(err, repository.ErrUserNotFound) {
		log.Printf("Failed to look up user by provider id: %v", err)
		return nil, errLookupFailed
	}

	// 2. Email match -> link, but ONLY if the provider verified a non-empty email.
	//    Without this gate, an attacker who registers at an IdP using a victim's
	//    email would be linked into the victim's account on first login (#167).
	existingUser, err = h.userRepo.GetByEmail(userInfo.Email)
	if err == nil {
		if userInfo.Email == "" || !userInfo.EmailVerified {
			return nil, errEmailNotVerified
		}
		// The other half: nobody checked who owns the address of an account
		// made with a password, or by a provider that did not verify it.
		// Whoever made it first may not be this person, and would keep their
		// password, sessions and API tokens after a link. The password is the
		// test, not email_verified alone: old password accounts and the
		// INITIAL_ADMIN_EMAIL admin have that flag without any check. The
		// owner connects the provider while signed in instead (LinkProvider).
		if existingUser.Password != nil {
			return nil, errAccountHasPassword
		}
		if !existingUser.EmailVerified {
			return nil, errAccountNotVerified
		}
		if err := h.userRepo.LinkOAuthProvider(existingUser.ID, string(provider), userInfo.ProviderID, avatarAfterLink(existingUser, userInfo)); err != nil {
			log.Printf("Failed to link OAuth provider: %v", err)
			return nil, errLinkFailed
		}
		refreshed, err := h.userRepo.GetByID(existingUser.ID)
		if err != nil {
			log.Printf("Failed to fetch user: %v", err)
			return nil, errFetchFailed
		}
		return refreshed, nil
	}
	if !errors.Is(err, repository.ErrUserNotFound) {
		log.Printf("Failed to look up user by email: %v", err)
		return nil, errLookupFailed
	}

	// 3. Brand-new user -> gated only by public registration. Unverified email is
	//    fine here: no pre-existing row exists, so there is nothing to take over.
	//    Refuse outright if the provider gave us no email: the column is
	//    NOT NULL/unique, so a blank email yields a malformed/colliding account.
	if userInfo.Email == "" {
		return nil, errMissingEmail
	}
	isEnabled, err := h.settingsRepo.IsPublicRegistrationEnabled(ctx)
	if err != nil {
		log.Printf("Failed to check registration setting: %v", err)
		return nil, errRegistrationCheck
	}
	if !isEnabled {
		return nil, errRegistrationDisabled
	}

	newUser := &models.User{
		Email:         userInfo.Email,
		Name:          userInfo.Name,
		Provider:      string(provider),
		ProviderID:    &userInfo.ProviderID,
		AvatarURL:     &userInfo.AvatarURL,
		EmailVerified: userInfo.EmailVerified, // persist honestly; never forced true
		Role:          "user",                 // Default role
		Password:      nil,                    // OAuth users don't have passwords
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := h.userRepo.Create(newUser); err != nil {
		log.Printf("Failed to create OAuth user: %v", err)
		return nil, errCreateFailed
	}
	return newUser, nil
}

// avatarAfterLink keeps a locally-uploaded avatar and otherwise adopts the
// provider's.
func avatarAfterLink(user *models.User, userInfo *models.OAuthUserInfo) *string {
	if isLocalAvatarUpload(user.AvatarURL) {
		return user.AvatarURL
	}
	return &userInfo.AvatarURL
}

// isLocalAvatarUpload reports whether the avatar is a locally-uploaded file
// (served from /uploads/) that must never be clobbered by a provider URL.
func isLocalAvatarUpload(avatarURL *string) bool {
	return avatarURL != nil && strings.HasPrefix(*avatarURL, "/uploads/")
}

// shouldRefreshAvatar reports whether the cached avatar should be replaced with
// the provider's URL. Local uploads are preserved, and an unchanged URL is left
// alone to avoid a redundant write on every login.
func shouldRefreshAvatar(current *string, providerURL string) bool {
	if isLocalAvatarUpload(current) {
		return false
	}
	return current == nil || *current != providerURL
}

// LinkProvider starts the flow that connects an OAuth provider to the signed-in
// user. A POST, so another site cannot start it in the user's name.
// POST /api/v1/auth/oauth/link/:provider
func (h *OAuthHandler) LinkProvider(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	providerStr := c.Params("provider")
	provider := models.OAuthProvider(providerStr)

	// Validate provider
	if !provider.IsValid() || provider == models.ProviderLocal {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid OAuth provider",
		})
	}

	// Check if provider is configured
	if !h.oauthService.IsProviderConfigured(provider) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("OAuth provider '%s' is not configured", provider),
		})
	}

	authURL, err := h.startOAuth(c, provider, "/settings/profile", false, userID)
	if err != nil {
		log.Printf("Failed to generate OAuth URL: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to initiate OAuth flow",
		})
	}

	return c.JSON(fiber.Map{"url": authURL})
}

// finishLink ends the flow LinkProvider started: back on the profile page with
// the provider connected, or with a code for the reason it was not. A code and
// not a message: the page shows its own text, not whatever a link puts there.
func (h *OAuthHandler) finishLink(c *fiber.Ctx, provider models.OAuthProvider, userInfo *models.OAuthUserInfo, userID string) error {
	// The browser must still be signed in as the user who asked
	if h.sessionUserID(c) != userID {
		return h.redirectToProfile(c, "link_error", "session")
	}

	if err := h.linkOAuthUser(userID, provider, userInfo); err != nil {
		if errors.Is(err, errIdentityInUse) {
			return h.redirectToProfile(c, "link_error", "in_use")
		}
		return h.redirectToProfile(c, "link_error", "failed")
	}
	return h.redirectToProfile(c, "linked", string(provider))
}

// linkOAuthUser connects the provider identity to the user, unless another
// account has it. Performs no HTTP calls, like resolveOAuthUser.
func (h *OAuthHandler) linkOAuthUser(userID string, provider models.OAuthProvider, userInfo *models.OAuthUserInfo) error {
	owner, err := h.userRepo.GetByProviderID(string(provider), userInfo.ProviderID)
	if err == nil && owner.ID != userID {
		return errIdentityInUse
	}
	if err != nil && !errors.Is(err, repository.ErrUserNotFound) {
		log.Printf("Failed to look up user by provider id: %v", err)
		return errLookupFailed
	}

	user, err := h.userRepo.GetByID(userID)
	if err != nil {
		log.Printf("Failed to fetch user: %v", err)
		return errFetchFailed
	}
	if err := h.userRepo.LinkOAuthProvider(userID, string(provider), userInfo.ProviderID, avatarAfterLink(user, userInfo)); err != nil {
		log.Printf("Failed to link OAuth provider: %v", err)
		return errLinkFailed
	}
	return nil
}

// sessionUserID returns the user of the browser's session cookie, "" without one.
func (h *OAuthHandler) sessionUserID(c *fiber.Ctx) string {
	claims, err := h.authService.ValidateToken(c.Cookies("auth_token"))
	if err != nil {
		return ""
	}
	userID, err := h.authService.GetUserIDFromToken(claims)
	if err != nil {
		return ""
	}
	return userID
}

// UnlinkProvider removes an OAuth provider link from the current user
// DELETE /api/v1/auth/oauth/unlink/:provider
func (h *OAuthHandler) UnlinkProvider(c *fiber.Ctx) error {
	userID, err := RequireUserID(c)
	if err != nil {
		return err
	}

	providerStr := c.Params("provider")
	provider := models.OAuthProvider(providerStr)

	// Validate provider
	if !provider.IsValid() || provider == models.ProviderLocal {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid OAuth provider",
		})
	}

	// Unlink the provider
	err = h.userRepo.UnlinkOAuthProvider(userID, string(provider))
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		if errors.Is(err, repository.ErrProviderNotLinked) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Provider not linked to this account",
			})
		}
		log.Printf("Failed to unlink OAuth provider: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	// Get updated user info
	user, err := h.userRepo.GetByID(userID)
	if err != nil {
		log.Printf("Failed to fetch user: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Provider unlinked successfully",
		"user":    user.ToResponse(),
	})
}

// GetProviderStatus returns the OAuth providers configuration status
// GET /api/v1/auth/oauth/providers
func (h *OAuthHandler) GetProviderStatus(c *fiber.Ctx) error {
	providers := []fiber.Map{
		{
			"name":      "google",
			"enabled":   h.oauthService.IsProviderConfigured(models.ProviderGoogle),
			"configure": h.oauthService.IsProviderConfigured(models.ProviderGoogle),
		},
		{
			"name":      "github",
			"enabled":   h.oauthService.IsProviderConfigured(models.ProviderGitHub),
			"configure": h.oauthService.IsProviderConfigured(models.ProviderGitHub),
		},
		{
			"name":      "discord",
			"enabled":   h.oauthService.IsProviderConfigured(models.ProviderDiscord),
			"configure": h.oauthService.IsProviderConfigured(models.ProviderDiscord),
		},
		{
			"name":      "oidc",
			"enabled":   h.oauthService.IsProviderConfigured(models.ProviderOIDC),
			"configure": h.oauthService.IsProviderConfigured(models.ProviderOIDC),
		},
	}

	return c.JSON(fiber.Map{
		"providers": providers,
	})
}

// Helper: loginUser creates a JWT token and sets the auth cookie
func (h *OAuthHandler) loginUser(c *fiber.Ctx, user *models.User, rememberMe bool) error {
	// Generate token with appropriate expiration (same logic as regular login)
	var token string
	var err error
	maxAge := 0 // Session cookie by default

	if rememberMe {
		// Remember me: 30 days for both token and cookie
		maxAge = 30 * 24 * 60 * 60 // 30 days in seconds
		token, err = h.authService.GenerateTokenWithExpiration(user.ID, user.Email, user.Role, 30*24*time.Hour)
	} else {
		// Session: 24 hours for token, session cookie (cleared on browser close)
		token, err = h.authService.GenerateToken(user.ID, user.Email, user.Role)
	}

	if err != nil {
		log.Printf("Failed to generate token: %v", err)
		return h.redirectWithError(c, "Failed to generate auth token")
	}

	// Set httpOnly cookie
	c.Cookie(utils.NewAuthCookie(token, maxAge, h.cookieConfig))

	// Update last activity
	_ = h.userRepo.UpdateLastActivity(user.ID)

	// Redirect to the frontend: the dashboard, or back to the page the user
	// had to sign in for
	page := h.returnPath(c)
	if page == "" {
		page = "/dashboard"
	}
	return c.Redirect(FrontendURL()+page, fiber.StatusTemporaryRedirect)
}

// returnPath is the page this sign-in was started for, "" for none. Only the
// consent page of an app that connects to /mcp: anything can be in ?redirect=,
// and a sign-in must not end on an address somebody else chose.
func (h *OAuthHandler) returnPath(c *fiber.Ctx) string {
	path := h.oauthService.GetRedirectFromState(c.Query("state"))
	// It goes into a header, where a line break would start a new one
	if !strings.HasPrefix(path, "/oauth/authorize?") || strings.ContainsFunc(path, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return ""
	}
	return path
}

// Helper: redirectToProfile redirects to the profile page with one query parameter
func (h *OAuthHandler) redirectToProfile(c *fiber.Ctx, key, value string) error {
	return c.Redirect(
		fmt.Sprintf("%s/settings/profile?%s=%s", FrontendURL(), key, url.QueryEscape(value)),
		fiber.StatusTemporaryRedirect,
	)
}

// FrontendURL is the public address of the web UI
func FrontendURL() string {
	if configured := os.Getenv("FRONTEND_URL"); configured != "" {
		return configured
	}
	return "http://localhost:3000"
}

// Helper: redirectWithError redirects to the login page with an error message
func (h *OAuthHandler) redirectWithError(c *fiber.Ctx, message string) error {
	params := url.Values{"error": {message}}
	if page := h.returnPath(c); page != "" {
		params.Set("next", page) // so the next try still ends there
	}
	return c.Redirect(FrontendURL()+"/login?"+params.Encode(), fiber.StatusTemporaryRedirect)
}
