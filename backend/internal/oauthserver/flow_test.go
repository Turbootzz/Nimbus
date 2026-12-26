package oauthserver_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/nimbus/backend/internal/mcpserver"
	"github.com/nimbus/backend/internal/middleware"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/oauthserver"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/services"
	"github.com/nimbus/backend/internal/testutil"
	"github.com/nimbus/backend/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// frontendURL is where the consent page is when nginx is not in front
	frontendURL = "http://localhost:3000"
	// documentApp is an app with a client metadata document
	documentApp = "https://claude.example/oauth/client.json"
	appRedirect = "https://claude.example/callback"
)

// Other IDs in every test: the rate limits count per user in the whole process
var alice, bob string

// nimbus is the part of main.go an AI client talks to, on a real port
type nimbus struct {
	origin   string
	db       *sql.DB
	server   *oauthserver.Server
	sessions map[string]string // by user
	client   *http.Client
	later    atomic.Int64 // how far the clock is ahead
}

var visitors atomic.Int32

// fromVisitor sends requests as nginx does: with the address of the visitor.
// Each test is another one, so they don't share a rate limit.
type fromVisitor struct{ ip string }

func (v fromVisitor) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("X-Real-IP", v.ip)
	return http.DefaultTransport.RoundTrip(req)
}

func newNimbus(t *testing.T) *nimbus {
	t.Helper()
	alice, bob = uuid.NewString(), uuid.NewString()
	t.Setenv("JWT_SECRET", "test-jwt-secret-of-at-least-32-characters")
	t.Setenv("FRONTEND_URL", frontendURL)

	db := testutil.DB(t)
	_, err := db.Exec(`INSERT INTO users (id, email, name, password) VALUES
		($1, 'alice@example.com', 'Alice', 'hash'), ($2, 'bob@example.com', 'Bob', 'hash')`, alice, bob)
	require.NoError(t, err)

	n := &nimbus{db: db, server: oauthserver.New(repository.NewOAuthGrantRepository(db)), sessions: map[string]string{}}
	n.server.UseClock(func() time.Time { return time.Now().Add(time.Duration(n.later.Load())) })
	visitor := visitors.Add(1)
	n.client = &http.Client{
		Transport:     fromVisitor{fmt.Sprintf("93.184.%d.%d", visitor/250, visitor%250+1)},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	documents := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id": "https://" + r.Host + r.URL.Path, "client_name": "Claude",
			"redirect_uris": []string{appRedirect, "http://localhost/callback"},
		})
	}))
	t.Cleanup(documents.Close)
	n.server.UseTransport(&http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // a test server under any name
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, documents.Listener.Addr().String())
		},
	})

	authService := services.NewAuthService()
	users, tokens := repository.NewUserRepository(db), repository.NewAPITokenRepository(db)
	for id, email := range map[string]string{alice: "alice@example.com", bob: "bob@example.com"} {
		n.sessions[id], err = authService.GenerateToken(id, email, "user")
		require.NoError(t, err)
	}

	app := fiber.New(fiber.Config{
		DisableStartupMessage: true, ProxyHeader: "X-Real-IP", EnableTrustedProxyCheck: true, EnableIPValidation: true,
		TrustedProxies: []string{"127.0.0.1", "::1"},
	})
	sessionAuth := middleware.AuthMiddleware(authService, users, tokens)
	n.server.Mount(app, sessionAuth, middleware.RequireSessionAuth())
	app.All("/mcp", mcpserver.NewHandler(mcpserver.Deps{Users: users, Tokens: tokens, OAuth: n.server}))
	ok := func(c *fiber.Ctx) error { return c.SendString("private") }
	app.Get("/api/v1/services", middleware.AuthMiddleware(authService, users, tokens, models.ScopeReadServices), ok)
	app.Get("/api/v1/users/me", sessionAuth, ok)
	app.Get("/api/v1/search", middleware.OptionalAuthMiddleware(authService, users, tokens, models.ScopeReadServices), func(c *fiber.Ctx) error {
		return c.JSON(c.Locals("user_id"))
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = app.Listener(listener) }()
	// Not app.Shutdown: fasthttp then races with queries that just ended
	t.Cleanup(func() { _ = listener.Close() })
	n.origin = "http://" + listener.Addr().String()
	return n
}

func (n *nimbus) wait(d time.Duration) { n.later.Add(int64(d)) }

// send makes a request; headers are pairs
func (n *nimbus) send(t *testing.T, method, target, body string, headers ...string) (*http.Response, string) {
	t.Helper()
	if strings.HasPrefix(target, "/") {
		target = n.origin + target
	}
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	require.NoError(t, err)
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := n.client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	read, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(read)
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var out T
	require.NoError(t, json.NewDecoder(bytes.NewBufferString(body)).Decode(&out), body)
	return out
}

func (n *nimbus) cookie(userID string) string { return "auth_token=" + n.sessions[userID] }

// answer does what the consent page does when the user presses a button
func (n *nimbus) answer(t *testing.T, userID, query, decision string) (*http.Response, string) {
	t.Helper()
	return n.send(t, "POST", "/api/v1/oauth/authorize?"+query, decision,
		"Cookie", n.cookie(userID), "Origin", frontendURL, "Content-Type", "application/json")
}

// approved returns the parameters the app gets back
func (n *nimbus) approved(t *testing.T, userID, query string, write bool) url.Values {
	t.Helper()
	resp, body := n.answer(t, userID, query, fmt.Sprintf(`{"approve":true,"write":%t}`, write))
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	back, err := url.Parse(decode[map[string]string](t, body)["redirect_to"])
	require.NoError(t, err)
	return back.Query()
}

// request is an authorization request an app makes, and its PKCE secret
type request struct {
	url.Values
	verifier string
}

func (n *nimbus) request(clientID, redirectURI string) request {
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	return request{url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"}, "state": {"xyz"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"resource": {n.origin + "/mcp"}, "scope": {"mcp write:dashboard"},
	}, verifier}
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Type    string `json:"token_type"`
	Expires int    `json:"expires_in"`
	Scope   string `json:"scope"`
	Error   string `json:"error"`
}

// token calls the token endpoint; an empty value removes a parameter
func (n *nimbus) token(t *testing.T, form url.Values) (int, tokens) {
	t.Helper()
	resp, body := n.send(t, "POST", "/api/v1/oauth/token", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	return resp.StatusCode, decode[tokens](t, body)
}

func codeForm(req request, code string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {req.Get("client_id")},
		"redirect_uri": {req.Get("redirect_uri")}, "code_verifier": {req.verifier}, "resource": {req.Get("resource")},
	}
}

func refreshForm(refreshToken string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}, "client_id": {documentApp}}
}

// signIn connects documentApp to a user's account
func (n *nimbus) signIn(t *testing.T, userID string, write bool) tokens {
	t.Helper()
	req := n.request(documentApp, appRedirect)
	status, got := n.token(t, codeForm(req, n.approved(t, userID, req.Encode(), write).Get("code")))
	require.Equal(t, http.StatusOK, status)
	return got
}

const listTools = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

// mcp calls /mcp and returns the status
func (n *nimbus) mcp(t *testing.T, headers ...string) *http.Response {
	t.Helper()
	resp, _ := n.send(t, "POST", "/mcp", listTools, append([]string{
		"Content-Type", "application/json", "Accept", "application/json, text/event-stream"}, headers...)...)
	return resp
}

func (n *nimbus) works(t *testing.T, accessToken string) bool {
	t.Helper()
	switch status := n.mcp(t, "Authorization", "Bearer "+accessToken).StatusCode; status {
	case http.StatusOK:
		return true
	case http.StatusUnauthorized:
		return false
	default:
		require.Failf(t, "unexpected answer of /mcp", "status %d", status)
		return false
	}
}

func (n *nimbus) register(t *testing.T, redirectURIs ...string) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"client_name": "Some app", "redirect_uris": redirectURIs})
	require.NoError(t, err)
	resp, answer := n.send(t, "POST", "/api/v1/oauth/register", string(body), "Content-Type", "application/json")
	return resp.StatusCode, decode[map[string]any](t, answer)
}

// A real MCP client that only knows the URL: it gets a 401, finds where to
// sign in, introduces itself, sends the user there and calls a tool.
func TestSignIn_SDKClientWithOnlyTheURL(t *testing.T) {
	for name, configure := range map[string]func(*auth.AuthorizationCodeHandlerConfig){
		"metadata document": func(config *auth.AuthorizationCodeHandlerConfig) {
			config.ClientIDMetadataDocumentConfig = &auth.ClientIDMetadataDocumentConfig{URL: documentApp}
			config.RedirectURL = "http://localhost:51234/callback" // another port than none
		},
		"registration": func(config *auth.AuthorizationCodeHandlerConfig) {
			config.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
				ClientName: "Some app", RedirectURIs: []string{"http://localhost:51234/callback"},
			}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			n := newNimbus(t)
			config := &auth.AuthorizationCodeHandlerConfig{
				Client: n.client,
				AuthorizationCodeFetcher: func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
					page, query, _ := strings.Cut(args.URL, "?")
					assert.Equal(t, frontendURL+"/oauth/authorize", page)
					back := n.approved(t, alice, query, true)
					return &auth.AuthorizationResult{Code: back.Get("code"), State: back.Get("state"), Iss: back.Get("iss")}, nil
				},
			}
			configure(config)
			handler, err := auth.NewAuthorizationCodeHandler(config)
			require.NoError(t, err)

			session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(),
				&mcp.StreamableClientTransport{Endpoint: n.origin + "/mcp", OAuthHandler: handler, HTTPClient: n.client}, nil)
			require.NoError(t, err)
			defer session.Close()
			listed, err := session.ListTools(t.Context(), nil)
			require.NoError(t, err)
			assert.NotEmpty(t, listed.Tools)
		})
	}
}

func TestDiscovery(t *testing.T) {
	n := newNimbus(t)

	resp := n.mcp(t)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Equal(t, `Bearer resource_metadata="`+n.origin+`/.well-known/oauth-protected-resource/mcp", scope="mcp write:dashboard"`,
		resp.Header.Get("WWW-Authenticate"))
	assert.Contains(t, n.mcp(t, "Authorization", "Bearer nimoauth_at_x").Header.Get("WWW-Authenticate"), `error="invalid_token"`)
	assert.Contains(t, n.mcp(t, "Authorization", "Bearer nimbus_x").Header.Get("WWW-Authenticate"), "resource_metadata=")

	type metadata struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
		Issuer   string   `json:"issuer"`
		Page     string   `json:"authorization_endpoint"`
		Token    string   `json:"token_endpoint"`
		PKCE     []string `json:"code_challenge_methods_supported"`
		Auth     []string `json:"token_endpoint_auth_methods_supported"`
		CIMD     bool     `json:"client_id_metadata_document_supported"`
		Iss      bool     `json:"authorization_response_iss_parameter_supported"`
	}
	get := func(path string, headers ...string) metadata {
		resp, body := n.send(t, "GET", path, "", headers...)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"), "it depends on the address")
		return decode[metadata](t, body)
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		assert.Equal(t, metadata{
			Resource: n.origin + "/mcp", Servers: []string{n.origin}, Scopes: []string{"mcp", "write:dashboard"},
		}, get(path))
	}
	const server = "/.well-known/oauth-authorization-server"
	assert.Equal(t, metadata{
		Issuer: n.origin, Page: frontendURL + "/oauth/authorize", Token: n.origin + "/api/v1/oauth/token",
		Scopes: []string{"mcp", "write:dashboard"}, PKCE: []string{"S256"}, Auth: []string{"none"}, CIMD: true, Iss: true,
	}, get(server))

	// Behind the bundled nginx: the address the user has, port included, and
	// the consent page on it
	got := get(server, "Host", "nimbus.example.com:8443", "X-Forwarded-Proto", "https")
	assert.Equal(t, "https://nimbus.example.com:8443", got.Issuer)
	assert.Equal(t, "https://nimbus.example.com:8443/oauth/authorize", got.Page)
	got = get(server, "Host", "192.168.1.5:3000", "X-Forwarded-Proto", "http")
	assert.Equal(t, "http://192.168.1.5:3000", got.Issuer)
	assert.Equal(t, "http://192.168.1.5:3000/oauth/authorize", got.Page)
	assert.Contains(t, n.mcp(t, "Host", "nimbus.example.com", "X-Forwarded-Proto", "https").Header.Get("WWW-Authenticate"),
		`resource_metadata="https://nimbus.example.com/.well-known/oauth-protected-resource/mcp"`)
}

// Only nginx on this machine is believed about the scheme
func TestDiscovery_IgnoresForwardedHeadersFromOthers(t *testing.T) {
	t.Setenv("FRONTEND_URL", frontendURL)
	app := fiber.New(fiber.Config{EnableTrustedProxyCheck: true, TrustedProxies: []string{"127.0.0.1", "::1"}})
	oauthserver.New(nil).Mount(app)
	req := httptest.NewRequest("GET", "http://nimbus.test:8080/.well-known/oauth-authorization-server", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	resp, err := app.Test(req) // comes from 0.0.0.0
	require.NoError(t, err)
	defer resp.Body.Close()
	var got map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
	assert.Equal(t, "http://nimbus.test:8080", got["issuer"])
	assert.Equal(t, frontendURL+"/oauth/authorize", got["authorization_endpoint"])
}

func TestAuthorize_DescribesTheRequest(t *testing.T) {
	n := newNimbus(t)
	describe := func(req request) (int, map[string]any) {
		resp, body := n.send(t, "GET", "/api/v1/oauth/authorize?"+req.Encode(), "", "Cookie", n.cookie(alice))
		return resp.StatusCode, decode[map[string]any](t, body)
	}

	status, got := describe(n.request(documentApp, appRedirect))
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, map[string]any{
		"app_name": "Claude", "app_host": "claude.example", "return_host": "claude.example", "local": false, "write": true, "email": "alice@example.com",
	}, got)

	readOnly := n.request(documentApp, "http://localhost:4567/callback")
	readOnly.Set("scope", "mcp offline_access")
	_, got = describe(readOnly)
	assert.Equal(t, false, got["write"])
	assert.Equal(t, true, got["local"])
	assert.Equal(t, "localhost:4567", got["return_host"])

	status, registered := n.register(t, appRedirect)
	require.Equal(t, http.StatusCreated, status)
	_, got = describe(n.request(registered["client_id"].(string), appRedirect))
	assert.Equal(t, "Some app", got["app_name"])
	assert.Equal(t, "", got["app_host"], "nothing backs the name")
	assert.Equal(t, false, got["write"], "so changing is not preselected")
}

func TestAuthorize_RefusesBadRequests(t *testing.T) {
	n := newNimbus(t)
	for name, tt := range map[string]struct {
		change url.Values
		code   string
		// what the app would hear, when it is known who that is
		appError string
	}{
		"unknown app":                  {url.Values{"client_id": {testutil.ID("nobody")}}, "unknown_app", ""},
		"no app":                       {url.Values{"client_id": {""}}, "unknown_app", ""},
		"odd app":                      {url.Values{"client_id": {"http://claude.example/client.json"}}, "unknown_app", ""},
		"another redirect":             {url.Values{"redirect_uri": {"https://evil.example/callback"}}, "redirect_mismatch", ""},
		"script redirect":              {url.Values{"redirect_uri": {"javascript:alert(1)"}}, "redirect_mismatch", ""},
		"no redirect":                  {url.Values{"redirect_uri": {""}}, "redirect_mismatch", ""},
		"implicit flow":                {url.Values{"response_type": {"token"}}, "invalid_request", "unsupported_response_type"},
		"no PKCE":                      {url.Values{"code_challenge": {""}, "code_challenge_method": {""}}, "invalid_request", "invalid_request"},
		"plain PKCE":                   {url.Values{"code_challenge_method": {"plain"}}, "invalid_request", "invalid_request"},
		"default PKCE method is plain": {url.Values{"code_challenge_method": {""}}, "invalid_request", "invalid_request"},
		"short challenge":              {url.Values{"code_challenge": {"abc"}}, "invalid_request", "invalid_request"},
		"challenge with a line break":  {url.Values{"code_challenge": {strings.Repeat("A", 43) + "\n"}}, "invalid_request", "invalid_request"},
		"another resource":             {url.Values{"resource": {"https://evil.example/mcp"}}, "invalid_request", "invalid_target"},
		"the REST API":                 {url.Values{"resource": {n.origin + "/api/v1"}}, "invalid_request", "invalid_target"},
	} {
		t.Run(name, func(t *testing.T) {
			req := n.request(documentApp, appRedirect)
			for key, value := range tt.change {
				req.Set(key, value[0])
			}
			resp, body := n.answer(t, alice, req.Encode(), `{"approve":true,"write":true}`)
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			problem := decode[struct {
				Code    string `json:"code"`
				Details struct {
					ReturnTo string `json:"return_to"`
				} `json:"details"`
			}](t, body)
			assert.Equal(t, tt.code, problem.Code)
			if tt.appError == "" {
				assert.Empty(t, problem.Details.ReturnTo, "nothing leads to an address that was not checked")
				return
			}
			back, err := url.Parse(problem.Details.ReturnTo)
			require.NoError(t, err)
			assert.Equal(t, "claude.example", back.Host)
			assert.Equal(t, tt.appError, back.Query().Get("error"))
			assert.Equal(t, "xyz", back.Query().Get("state"))
			assert.Equal(t, n.origin, back.Query().Get("iss"))
		})
	}
	var grants int
	require.NoError(t, n.db.QueryRow(`SELECT COUNT(*) FROM oauth_grants`).Scan(&grants))
	assert.Zero(t, grants)
}

func TestAuthorize_OnlyForTheUserInTheBrowser(t *testing.T) {
	n := newNimbus(t)
	path := "/api/v1/oauth/authorize?" + n.request(documentApp, appRedirect).Encode()
	const yes = `{"approve":true,"write":true}`
	access := n.signIn(t, alice, true).Access

	for name, tt := range map[string]struct {
		headers []string
		status  int
	}{
		"not signed in":  {[]string{"Origin", frontendURL, "Content-Type", "application/json"}, http.StatusUnauthorized},
		"an OAuth token": {[]string{"Authorization", "Bearer " + access, "Origin", frontendURL, "Content-Type", "application/json"}, http.StatusUnauthorized},
		"an API token": {[]string{"Authorization", "Bearer " + n.apiToken(t, models.ScopeMCP, models.ScopeReadServices, models.ScopeWriteServices),
			"Origin", frontendURL, "Content-Type", "application/json"}, http.StatusForbidden},
		"another site":            {[]string{"Cookie", n.cookie(alice), "Origin", "https://evil.example", "Content-Type", "application/json"}, http.StatusForbidden},
		"another port":            {[]string{"Cookie", n.cookie(alice), "Origin", "http://localhost:9000", "Content-Type", "application/json"}, http.StatusForbidden},
		"no origin":               {[]string{"Cookie", n.cookie(alice), "Content-Type", "application/json"}, http.StatusForbidden},
		"an opaque origin":        {[]string{"Cookie", n.cookie(alice), "Origin", "null", "Content-Type", "application/json"}, http.StatusForbidden},
		"a form of another page":  {[]string{"Cookie", n.cookie(alice), "Origin", frontendURL, "Content-Type", "text/plain"}, http.StatusForbidden},
		"JSON hidden in the type": {[]string{"Cookie", n.cookie(alice), "Origin", frontendURL, "Content-Type", "text/plain; application/json"}, http.StatusForbidden},
		"the frontend":            {[]string{"Cookie", n.cookie(alice), "Origin", frontendURL, "Content-Type", "application/json"}, http.StatusOK},
		"behind nginx": {[]string{"Cookie", n.cookie(alice), "Origin", "http://" + strings.TrimPrefix(n.origin, "http://"),
			"Content-Type", "application/json; charset=utf-8"}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			resp, body := n.send(t, "POST", path, yes, tt.headers...)
			assert.Equal(t, tt.status, resp.StatusCode, body)
			assert.Equal(t, tt.status == http.StatusOK, strings.Contains(body, "code="))
		})
	}
	for _, path := range []string{path, "/api/v1/oauth/connections"} {
		resp, _ := n.send(t, "GET", path, "", "Authorization", "Bearer "+access)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, path)
	}
}

func (n *nimbus) apiToken(t *testing.T, scopes ...string) string {
	t.Helper()
	token, hash, prefix, err := utils.GenerateAPIToken()
	require.NoError(t, err)
	_, err = n.db.Exec(`INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, scopes) VALUES ($1, 'Test', $2, $3, $4)`,
		alice, hash, prefix, strings.Join(scopes, " "))
	require.NoError(t, err)
	return token
}

func TestAuthorize_Deny(t *testing.T) {
	n := newNimbus(t)
	resp, body := n.answer(t, alice, n.request(documentApp, appRedirect).Encode(), `{"approve":false,"write":true}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, appRedirect+"?error=access_denied&iss="+url.QueryEscape(n.origin)+"&state=xyz",
		decode[map[string]string](t, body)["redirect_to"])
	assert.Empty(t, n.connections(t, alice))
}

func TestToken_CodeAndScopes(t *testing.T) {
	n := newNimbus(t)
	req := n.request(documentApp, appRedirect)
	back := n.approved(t, alice, req.Encode(), true)
	assert.Equal(t, "xyz", back.Get("state"))
	assert.Equal(t, n.origin, back.Get("iss"))
	assert.Empty(t, n.connections(t, alice), "not connected before the app has its tokens")

	status, got := n.token(t, codeForm(req, back.Get("code")))
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "Bearer", got.Type)
	assert.Equal(t, 3600, got.Expires)
	assert.Equal(t, "mcp write:dashboard", got.Scope)
	assert.True(t, n.works(t, got.Access))
	assert.False(t, n.works(t, got.Refresh), "a refresh token is no access token")
	assert.False(t, n.works(t, back.Get("code")))

	// The user's choice counts, not what the app asked for
	assert.Equal(t, "mcp", n.signIn(t, alice, false).Scope)

	// Nothing that is handed out can be read back from the database
	var stored string
	require.NoError(t, n.db.QueryRow(`SELECT string_agg(token_hash || code_challenge, ' ') FROM oauth_tokens`).Scan(&stored))
	for _, secret := range []string{got.Access, got.Refresh, back.Get("code"), req.verifier} {
		assert.NotContains(t, stored, secret)
	}

	// An access token lasts an hour
	n.wait(time.Hour + time.Second)
	assert.False(t, n.works(t, got.Access))
}

func TestToken_CodeIsBoundToTheRequest(t *testing.T) {
	n := newNimbus(t)
	req := n.request(documentApp, appRedirect)
	form := codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code"))

	for name, change := range map[string]url.Values{
		"another app":           {"client_id": {"https://evil.example/client.json"}},
		"another redirect":      {"redirect_uri": {"http://localhost/callback"}},
		"no redirect":           {"redirect_uri": {""}},
		"another verifier":      {"code_verifier": {strings.Repeat("a", 43)}},
		"the challenge":         {"code_verifier": {req.Get("code_challenge")}},
		"no verifier":           {"code_verifier": {""}},
		"another resource":      {"resource": {"https://evil.example/mcp"}},
		"unknown code":          {"code": {"nimoauth_code_x"}},
		"the code as a refresh": {"grant_type": {"refresh_token"}, "refresh_token": form["code"]},
		"another grant type":    {"grant_type": {"client_credentials"}},
	} {
		wrong := url.Values{}
		for key, value := range form {
			wrong[key] = value
		}
		for key, value := range change {
			wrong[key] = value
		}
		status, got := n.token(t, wrong)
		assert.Equal(t, http.StatusBadRequest, status, name)
		assert.NotEmpty(t, got.Error, name)
		assert.Empty(t, got.Access, name)
	}
	// None of that used up the code: a thief without the verifier can't end
	// the user's sign-in either
	status, _ := n.token(t, form)
	assert.Equal(t, http.StatusOK, status)
}

func TestToken_RequestFormat(t *testing.T) {
	n := newNimbus(t)
	for name, tt := range map[string]struct{ contentType, body, error string }{
		"JSON":            {"application/json", `{"grant_type":"refresh_token"}`, "invalid_request"},
		"twice the same":  {"application/x-www-form-urlencoded", "grant_type=refresh_token&client_id=a&client_id=b", "invalid_request"},
		"unknown client":  {"application/x-www-form-urlencoded", "grant_type=refresh_token&refresh_token=x&client_id=" + testutil.ID("gone"), "invalid_client"},
		"no client":       {"application/x-www-form-urlencoded", "grant_type=refresh_token&refresh_token=x", "invalid_client"},
		"unknown refresh": {"application/x-www-form-urlencoded", refreshForm("nimoauth_rt_x").Encode(), "invalid_grant"},
	} {
		resp, body := n.send(t, "POST", "/api/v1/oauth/token", tt.body, "Content-Type", tt.contentType)
		assert.Equal(t, tt.error, decode[tokens](t, body).Error, name)
		if tt.error == "invalid_client" {
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, name)
		} else {
			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, name)
		}
	}
	resp, _ := n.send(t, "POST", "/api/v1/oauth/token", strings.Repeat("a", 65<<10), "Content-Type", "application/x-www-form-urlencoded")
	assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
}

func TestToken_ReplayedCodeEndsTheConnection(t *testing.T) {
	n := newNimbus(t)
	other := n.signIn(t, alice, true)
	req := n.request(documentApp, appRedirect)
	form := codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code"))
	_, first := n.token(t, form)
	require.True(t, n.works(t, first.Access))

	status, got := n.token(t, form)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "invalid_grant", got.Error)
	assert.False(t, n.works(t, first.Access))
	_, got = n.token(t, refreshForm(first.Refresh))
	assert.Equal(t, "invalid_grant", got.Error)
	assert.True(t, n.works(t, other.Access), "the user's other connection has nothing to do with it")
}

func TestToken_CodeExpires(t *testing.T) {
	n := newNimbus(t)
	req := n.request(documentApp, appRedirect)
	form := codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code"))
	n.wait(5*time.Minute + time.Second)
	status, got := n.token(t, form)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "invalid_grant", got.Error)
}

// Of many requests with one code exactly one gets tokens, and the others end
// the connection
func TestToken_ConcurrentUseOfOneCode(t *testing.T) {
	n := newNimbus(t)
	req := n.request(documentApp, appRedirect)
	form := codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code"))
	results := make(chan int)
	for range 8 {
		go func() {
			resp, err := n.client.PostForm(n.origin+"/api/v1/oauth/token", form)
			if err != nil {
				results <- 0
				return
			}
			resp.Body.Close()
			results <- resp.StatusCode
		}()
	}
	count := map[int]int{}
	for range 8 {
		count[<-results]++
	}
	assert.Equal(t, map[int]int{http.StatusOK: 1, http.StatusBadRequest: 7}, count)
	assert.Empty(t, n.connections(t, alice))
}

func TestToken_RefreshRotates(t *testing.T) {
	n := newNimbus(t)
	first := n.signIn(t, alice, true)

	n.wait(2 * time.Hour)
	status, second := n.token(t, refreshForm(first.Refresh))
	require.Equal(t, http.StatusOK, status)
	assert.NotEqual(t, first.Refresh, second.Refresh)
	assert.Equal(t, "mcp write:dashboard", second.Scope)
	assert.True(t, n.works(t, second.Access))
	assert.Len(t, n.connections(t, alice), 1, "still one connection")

	// A lost response, or two refreshes at once: the old one works a moment longer
	n.wait(20 * time.Second)
	status, third := n.token(t, refreshForm(first.Refresh))
	require.Equal(t, http.StatusOK, status)
	assert.True(t, n.works(t, third.Access))
	assert.True(t, n.works(t, second.Access))

	// The grace counts from the first use, not the last
	n.wait(15 * time.Second)
	status, got := n.token(t, refreshForm(first.Refresh))
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "invalid_grant", got.Error)
	for _, ended := range []tokens{second, third} {
		assert.False(t, n.works(t, ended.Access))
		_, got = n.token(t, refreshForm(ended.Refresh))
		assert.Equal(t, "invalid_grant", got.Error)
	}
	assert.Empty(t, n.connections(t, alice))
}

// Somebody who used a stolen token within the grace has tokens too. That does
// not last: only one of the two can go on.
func TestToken_RefreshHasNoSecondLife(t *testing.T) {
	n := newNimbus(t)
	first := n.signIn(t, alice, true)
	_, app := n.token(t, refreshForm(first.Refresh))
	_, thief := n.token(t, refreshForm(first.Refresh))
	require.NotEmpty(t, thief.Refresh)

	n.wait(time.Hour)
	status, thief := n.token(t, refreshForm(thief.Refresh))
	require.Equal(t, http.StatusOK, status)
	require.Len(t, n.connections(t, alice), 1)
	_, got := n.token(t, refreshForm(app.Refresh))
	assert.Equal(t, "invalid_grant", got.Error)
	assert.False(t, n.works(t, thief.Access))
	assert.Empty(t, n.connections(t, alice))
}

// Once the app went on, the old token is of no use within the grace either:
// it would start a second line of tokens next to that of the app
func TestToken_NoGraceOnceTheAppWentOn(t *testing.T) {
	n := newNimbus(t)
	first := n.signIn(t, alice, true)
	_, second := n.token(t, refreshForm(first.Refresh))
	status, third := n.token(t, refreshForm(second.Refresh))
	require.Equal(t, http.StatusOK, status)

	_, got := n.token(t, refreshForm(first.Refresh))
	assert.Equal(t, "invalid_grant", got.Error)
	assert.False(t, n.works(t, third.Access))
	assert.Empty(t, n.connections(t, alice))
}

func TestToken_RefreshIsLimited(t *testing.T) {
	n := newNimbus(t)
	current, other := n.signIn(t, alice, true), n.signIn(t, alice, true)
	first := current
	status := http.StatusOK
	for range 30 {
		status, current = n.token(t, refreshForm(current.Refresh))
		require.Equal(t, http.StatusOK, status)
	}
	status, got := n.token(t, refreshForm(current.Refresh))
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "temporarily_unavailable", got.Error)
	assert.True(t, n.works(t, current.Access), "it ends nothing")
	status, _ = n.token(t, refreshForm(other.Refresh))
	assert.Equal(t, http.StatusOK, status, "per connection")

	// A token that was used before ends the connection all the same
	n.wait(time.Minute)
	_, got = n.token(t, refreshForm(first.Refresh))
	assert.Equal(t, "invalid_grant", got.Error)
	assert.False(t, n.works(t, current.Access))
}

func TestToken_RefreshIsBoundToTheApp(t *testing.T) {
	n := newNimbus(t)
	first := n.signIn(t, alice, true)
	stolen := refreshForm(first.Refresh)
	stolen.Set("client_id", "https://evil.example/client.json")
	_, got := n.token(t, stolen)
	assert.Equal(t, "invalid_grant", got.Error)
	asRefresh := refreshForm(first.Access)
	_, got = n.token(t, asRefresh)
	assert.Equal(t, "invalid_grant", got.Error)
	status, _ := n.token(t, refreshForm(first.Refresh))
	assert.Equal(t, http.StatusOK, status)
}

func TestToken_RefreshExpiresAfter90DaysWithoutUse(t *testing.T) {
	n := newNimbus(t)
	current := n.signIn(t, alice, true)
	for range 3 { // every use starts the 90 days again
		n.wait(80 * 24 * time.Hour)
		status, next := n.token(t, refreshForm(current.Refresh))
		require.Equal(t, http.StatusOK, status)
		current = next
	}
	n.wait(91 * 24 * time.Hour)
	assert.Empty(t, n.connections(t, alice))
	_, got := n.token(t, refreshForm(current.Refresh))
	assert.Equal(t, "invalid_grant", got.Error)
}

func TestRevoke(t *testing.T) {
	n := newNimbus(t)
	revoke := func(token string) int {
		resp, _ := n.send(t, "POST", "/api/v1/oauth/revoke", url.Values{"token": {token}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
		return resp.StatusCode
	}
	for name, pick := range map[string]func(tokens) string{
		"access token":  func(got tokens) string { return got.Access },
		"refresh token": func(got tokens) string { return got.Refresh },
	} {
		got, other := n.signIn(t, alice, true), n.signIn(t, bob, true)
		assert.Equal(t, http.StatusOK, revoke(pick(got)), name)
		assert.False(t, n.works(t, got.Access), name)
		_, refreshed := n.token(t, refreshForm(got.Refresh))
		assert.Equal(t, "invalid_grant", refreshed.Error, name)
		assert.True(t, n.works(t, other.Access), name)
	}
	assert.Equal(t, http.StatusOK, revoke("unknown"), "says nothing about what exists")
}

// The token is for /mcp and /mcp only takes the token: not the session that a
// website could make the browser send.
func TestTokensAndSessionsStayApart(t *testing.T) {
	n := newNimbus(t)
	got := n.signIn(t, alice, true)

	for _, path := range []string{"/api/v1/services", "/api/v1/users/me"} {
		for _, headers := range [][]string{{"Authorization", "Bearer " + got.Access}, {"Cookie", "auth_token=" + got.Access}} {
			resp, body := n.send(t, "GET", path, "", headers...)
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, path)
			assert.NotContains(t, body, "private")
		}
	}
	_, body := n.send(t, "GET", "/api/v1/search", "", "Authorization", "Bearer "+got.Access)
	assert.Equal(t, "null", body, "nobody, where signing in is optional")

	assert.Equal(t, http.StatusUnauthorized, n.mcp(t, "Cookie", n.cookie(alice)).StatusCode)
	assert.Equal(t, http.StatusUnauthorized, n.mcp(t, "Authorization", "Bearer "+n.sessions[alice]).StatusCode)
	assert.Equal(t, http.StatusUnauthorized, n.mcp(t, "Cookie", "auth_token="+got.Access).StatusCode)
	assert.Equal(t, http.StatusOK, n.mcp(t, "Authorization", "Bearer "+got.Access, "Cookie", n.cookie(bob)).StatusCode)
	assert.Equal(t, http.StatusOK, n.mcp(t, "Authorization", "Bearer "+n.apiToken(t, models.ScopeMCP)).StatusCode, "API tokens still work")
}

type connected struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Host       string     `json:"host"`
	Verified   bool       `json:"verified"`
	Write      bool       `json:"write"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (n *nimbus) connections(t *testing.T, userID string) []connected {
	t.Helper()
	resp, body := n.send(t, "GET", "/api/v1/oauth/connections", "", "Cookie", n.cookie(userID))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return decode[[]connected](t, body)
}

func TestConnections(t *testing.T) {
	n := newNimbus(t)
	got := n.signIn(t, alice, false)
	_, registered := n.register(t, "http://localhost/cb")
	req := n.request(registered["client_id"].(string), "http://localhost:99/cb")
	status, _ := n.token(t, codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code")))
	require.Equal(t, http.StatusOK, status)

	list := n.connections(t, alice)
	require.Len(t, list, 2)
	assert.Equal(t, []any{"Some app", "localhost:99", false, true}, []any{list[0].Name, list[0].Host, list[0].Verified, list[0].Write})
	assert.Equal(t, []any{"Claude", "claude.example", true, false}, []any{list[1].Name, list[1].Host, list[1].Verified, list[1].Write})
	assert.NotNil(t, list[1].LastUsedAt)
	assert.Empty(t, n.connections(t, bob))

	disconnect := func(userID, id string) int {
		resp, _ := n.send(t, "DELETE", "/api/v1/oauth/connections/"+id, "", "Cookie", n.cookie(userID))
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusNotFound, disconnect(bob, list[1].ID), "somebody else's")
	assert.True(t, n.works(t, got.Access))
	assert.Equal(t, http.StatusNoContent, disconnect(alice, list[1].ID))
	assert.False(t, n.works(t, got.Access))
	_, refreshed := n.token(t, refreshForm(got.Refresh))
	assert.Equal(t, "invalid_grant", refreshed.Error)
	assert.Equal(t, http.StatusNotFound, disconnect(alice, list[1].ID))
	assert.Equal(t, http.StatusNotFound, disconnect(alice, "nonsense"))
	assert.Len(t, n.connections(t, alice), 1)

	// Gone with the user
	bobs := n.signIn(t, bob, true)
	_, err := n.db.Exec(`DELETE FROM users WHERE id = $1`, bob)
	require.NoError(t, err)
	assert.False(t, n.works(t, bobs.Access))
}

func TestRegister(t *testing.T) {
	n := newNimbus(t)
	status, got := n.register(t, "https://claude.example/callback", "cursor://auth/callback")
	assert.Equal(t, http.StatusCreated, status)
	assert.Equal(t, "none", got["token_endpoint_auth_method"])
	assert.NotContains(t, got, "client_secret")
	assert.Equal(t, []any{"https://claude.example/callback", "cursor://auth/callback"}, got["redirect_uris"])

	for _, uris := range [][]string{
		nil, {"javascript:alert(1)"}, {"https://claude.example/callback", "http://evil.example/"}, make([]string, 11),
		{"https://claude.example/" + strings.Repeat("a", 1000)},
	} {
		status, got := n.register(t, uris...)
		assert.Equal(t, http.StatusBadRequest, status, uris)
		assert.Equal(t, "invalid_redirect_uri", got["error"], uris)
	}
	resp, _ := n.send(t, "POST", "/api/v1/oauth/register", "not json")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// The ID of an app that registered itself holds what it said, and anyone can
// make one up: it gets the checks of a registration
func TestRegister_IDIsNotTrusted(t *testing.T) {
	n := newNimbus(t)
	id := func(raw string) string { return "nimoauth_app_" + base64.RawURLEncoding.EncodeToString([]byte(raw)) }
	_, registered := n.register(t, appRedirect)
	require.Equal(t, id(`{"n":"Some app","r":["`+appRedirect+`"]}`), registered["client_id"])

	for _, made := range []string{
		"", "nimoauth_app_", "nimoauth_app_!", id("null"), id("not json"), id(`{"n":"App","r":[]}`), testutil.ID("app"),
		id(`{"n":"App","r":["` + appRedirect + `","javascript:alert(1)"]}`),
		id(`{"n":"Cla\u202eude","r":["` + appRedirect + `"]}`),
		id(`{"n":"App","r":["` + appRedirect + `"],"x":1}`),
		id(`{"n":"App","r":["` + appRedirect + strings.Repeat("a", 1000) + `"]}`),
	} {
		resp, body := n.answer(t, alice, n.request(made, appRedirect).Encode(), `{"approve":true}`)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, made)
		assert.Contains(t, body, "unknown_app", made)
		status, got := n.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}, "client_id": {made}})
		assert.Equal(t, http.StatusUnauthorized, status, "the app hears that it has to register again")
		assert.Equal(t, "invalid_client", got.Error)
	}
}

func TestDeleteExpired(t *testing.T) {
	n := newNimbus(t)
	count := func(table string) (rows int) {
		require.NoError(t, n.db.QueryRow(`SELECT COUNT(*) FROM `+table).Scan(&rows))
		return rows
	}
	clean := func() {
		_, err := n.server.DeleteExpired(t.Context())
		require.NoError(t, err)
	}
	req := n.request(documentApp, appRedirect)
	form := codeForm(req, n.approved(t, alice, req.Encode(), true).Get("code"))
	abandoned := n.request(documentApp, appRedirect)
	n.approved(t, alice, abandoned.Encode(), true)

	clean()
	assert.Equal(t, 2, count("oauth_grants"), "waiting for the app to trade its code")
	status, got := n.token(t, form)
	require.Equal(t, http.StatusOK, status)

	// A day later: the connection stays, the rest goes
	n.wait(25 * time.Hour)
	clean()
	assert.Equal(t, 1, count("oauth_grants"))
	assert.Equal(t, 1, count("oauth_tokens"), "only the refresh token")
	status, _ = n.token(t, refreshForm(got.Refresh))
	assert.Equal(t, http.StatusOK, status)

	n.wait(91 * 24 * time.Hour)
	clean()
	for _, table := range []string{"oauth_grants", "oauth_tokens"} {
		assert.Zero(t, count(table), table)
	}
}
