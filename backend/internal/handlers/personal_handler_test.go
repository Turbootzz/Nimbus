package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// guestApp is the guest routes and one protected route, wired like main
// does: nginx in the image sets X-Real-IP to the address that connected
func guestApp(t *testing.T, guestEmail string) *fiber.App {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-secret-for-jwt-token-generation-minimum-32-chars")
	db := setupAuthTestDB(t)
	t.Cleanup(func() { db.Close() })

	now := time.Now()
	for _, user := range []*models.User{
		{ID: "11111111-1111-4111-8111-111111111111", Email: "invitado@home.arpa", Name: "Invitado", Role: "user", CreatedAt: now, UpdatedAt: now},
		{ID: "22222222-2222-4222-8222-222222222222", Email: "admin@home.arpa", Name: "Admin", Role: "admin", CreatedAt: now, UpdatedAt: now},
	} {
		createUserDirectly(t, db, user)
	}

	users := repository.NewUserRepository(db)
	auth := services.NewAuthService()
	var guest *services.LANGuest
	if guestEmail != "" {
		var err error
		guest, err = services.NewLANGuest(guestEmail, "192.168.1.0/24,192.168.50.0/24", "192.168.1.25", "192.168.1.22")
		require.NoError(t, err)
	}
	handler := NewLANGuestHandler(guest, users, auth, services.NewBoardService(repository.NewBoardRepository(db)))

	app := fiber.New(fiber.Config{ProxyHeader: "X-Real-IP"})
	app.Get("/guest/session", handler.Status)
	app.Post("/guest/session", handler.Login)
	protected := app.Group("/things", middleware.AuthMiddleware(auth, users, repository.NewAPITokenRepository(db)))
	ok := func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) }
	protected.Get("/", ok)
	protected.Put("/", ok)
	protected.Post("/", ok)
	protected.Delete("/", ok)
	return app
}

// guestRequest is a request as the backend gets it: peer is who connected
// to the image, forwardedFor the chain nginx passed on
func guestRequest(method, path, peer, forwardedFor string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-Real-IP", peer)
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func guestAvailable(t *testing.T, app *fiber.App, peer, forwardedFor string) bool {
	t.Helper()
	resp, err := app.Test(guestRequest(http.MethodGet, "/guest/session", peer, forwardedFor))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body struct {
		Available bool `json:"available"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	return body.Available
}

func TestLANGuest_SessionIsReadOnly(t *testing.T) {
	app := guestApp(t, "invitado@home.arpa")

	// A PC at home, through Caddy (192.168.1.22)
	const caddy, pc = "192.168.1.22", "192.168.1.50, 192.168.1.22"
	assert.True(t, guestAvailable(t, app, caddy, pc))

	resp, err := app.Test(guestRequest(http.MethodPost, "/guest/session", caddy, pc))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body struct {
		User     models.UserResponse `json:"user"`
		Redirect string              `json:"redirect"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "invitado@home.arpa", body.User.Email)
	assert.Equal(t, "/dashboard", body.Redirect, "no shared board: the guest's own dashboard")

	token := extractTokenFromCookie(resp)
	require.NotEmpty(t, token)
	parsed, _, err := new(jwt.Parser).ParseUnverified(token, jwt.MapClaims{})
	require.NoError(t, err)
	assert.Equal(t, models.SessionRoleGuest, parsed.Claims.(jwt.MapClaims)["role"])
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "auth_token" {
			assert.True(t, cookie.HttpOnly)
			assert.Zero(t, cookie.MaxAge, "gone when the browser closes")
		}
	}

	// The session reads, and does nothing else
	for method, want := range map[string]int{
		http.MethodGet:    http.StatusNoContent,
		http.MethodPut:    http.StatusForbidden,
		http.MethodPost:   http.StatusForbidden,
		http.MethodDelete: http.StatusForbidden,
	} {
		req := httptest.NewRequest(method, "/things/", nil)
		req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
		resp, err := app.Test(req)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, want, resp.StatusCode, method)
	}
}

func TestLANGuest_WhoIsLetIn(t *testing.T) {
	app := guestApp(t, "invitado@home.arpa")

	cases := []struct {
		name               string
		peer, forwardedFor string
		want               bool
	}{
		{"a PC at home through Caddy", "192.168.1.22", "192.168.1.50, 192.168.1.22", true},
		{"the second network through Caddy", "192.168.1.22", "192.168.50.7, 192.168.1.22", true},
		{"a PC at home straight to the port", "192.168.1.50", "192.168.1.50", true},
		{"Tailscale through Caddy: everything arrives from the subnet router", "192.168.1.22", "192.168.1.25, 192.168.1.22", false},
		{"Tailscale straight to the port", "192.168.1.25", "192.168.1.25", false},
		{"outside, claiming a home address", "203.0.113.9", "192.168.1.50, 203.0.113.9", false},
		{"a home address Caddy was given by the client is not the client", "192.168.1.22", "192.168.1.50, 203.0.113.9, 192.168.1.22", false},
		{"Caddy without a chain", "192.168.1.22", "", false},
		{"a chain that can't be read", "192.168.1.22", "unknown, 192.168.1.22", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, guestAvailable(t, app, tc.peer, tc.forwardedFor))

			resp, err := app.Test(guestRequest(http.MethodPost, "/guest/session", tc.peer, tc.forwardedFor))
			require.NoError(t, err)
			resp.Body.Close()
			if tc.want {
				assert.Equal(t, http.StatusOK, resp.StatusCode)
			} else {
				assert.Equal(t, http.StatusForbidden, resp.StatusCode)
				assert.Empty(t, extractTokenFromCookie(resp))
			}
		})
	}
}

func TestLANGuest_OnlyTheLoginPageMayAsk(t *testing.T) {
	app := guestApp(t, "invitado@home.arpa")
	const caddy, pc = "192.168.1.22", "192.168.1.50, 192.168.1.22"

	// What another site can make a browser send: a form, or a marked cross-site request
	form := guestRequest(http.MethodPost, "/guest/session", caddy, pc)
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	crossSite := guestRequest(http.MethodPost, "/guest/session", caddy, pc)
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	noType := guestRequest(http.MethodPost, "/guest/session", caddy, pc)
	noType.Header.Del("Content-Type")

	for name, req := range map[string]*http.Request{"form": form, "cross-site": crossSite, "no content type": noType} {
		resp, err := app.Test(req)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode, name)
		assert.Empty(t, extractTokenFromCookie(resp), name)
	}
}

func TestLANGuest_NeverAnAdminAndOffByDefault(t *testing.T) {
	const caddy, pc = "192.168.1.22", "192.168.1.50, 192.168.1.22"

	// The account named is an admin: nobody gets in
	app := guestApp(t, "admin@home.arpa")
	resp, err := app.Test(guestRequest(http.MethodPost, "/guest/session", caddy, pc))
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.Empty(t, extractTokenFromCookie(resp))

	// The account does not exist
	app = guestApp(t, "nadie@home.arpa")
	resp, err = app.Test(guestRequest(http.MethodPost, "/guest/session", caddy, pc))
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)

	// Not set up
	app = guestApp(t, "")
	assert.False(t, guestAvailable(t, app, caddy, pc))
	resp, err = app.Test(guestRequest(http.MethodPost, "/guest/session", caddy, pc))
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}
