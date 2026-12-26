package oauthserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/nimbus/backend/internal/handlers"
	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/utils"
)

const (
	mcpPath      = "/mcp"
	metadataPath = "/.well-known/oauth-protected-resource"
	apiPath      = "/api/v1/oauth"
	// The consent page, in the frontend
	consentPath = "/oauth/authorize"

	// The app-wide body limit is sized for wallpaper uploads
	maxBodyBytes = 64 << 10
)

// Mount adds the routes. session lets only a signed-in browser through, never
// an API token: whoever can approve an app here gets a new token out of it.
func (s *Server) Mount(app *fiber.App, session ...fiber.Handler) {
	app.Get(metadataPath, s.resourceMetadata)
	app.Get(metadataPath+mcpPath, s.resourceMetadata)
	app.Get("/.well-known/oauth-authorization-server", s.serverMetadata)

	// For the app itself
	public := app.Group(apiPath, limitBody)
	public.Post("/token", s.handleToken)
	public.Post("/revoke", s.handleRevoke)
	public.Post("/register", s.handleRegister)

	// For the user in the browser. Checking a request can make Nimbus fetch
	// the app's document, hence the limit.
	authorize := public.Group("/authorize", append(session, handlers.RateLimit("oauth-authorize", 60))...)
	authorize.Get("/", s.describe)
	authorize.Post("/", s.decide)
	connections := public.Group("/connections", session...)
	connections.Get("/", s.listConnections)
	connections.Delete("/:id<guid>", s.deleteConnection)
}

func limitBody(c *fiber.Ctx) error {
	if len(c.BodyRaw()) > maxBodyBytes {
		return c.SendStatus(fiber.StatusRequestEntityTooLarge)
	}
	return c.Next()
}

// behindProxy: the bundled nginx passes the scheme of the outside address on.
// Only believed from this machine itself, like X-Real-IP in main.go.
func behindProxy(c *fiber.Ctx) bool {
	return c.IsProxyTrusted() && c.Get(fiber.HeaderXForwardedProto) != ""
}

// origin is the address the client used for this request. It is the issuer:
// Nimbus has no setting for its own address, and can have more than one.
func origin(c *fiber.Ctx) string {
	scheme := "http"
	if behindProxy(c) && strings.EqualFold(c.Get(fiber.HeaderXForwardedProto), "https") {
		scheme = "https"
	}
	return scheme + "://" + string(c.Context().Host())
}

// consentPage is the address of the frontend's page. Behind nginx it has the
// same origin; otherwise the backend is reached directly and the frontend is
// somewhere else.
func consentPage(c *fiber.Ctx) string {
	if behindProxy(c) {
		return origin(c) + consentPath
	}
	return strings.TrimSuffix(handlers.FrontendURL(), "/") + consentPath
}

// Challenge is the WWW-Authenticate header of a 401 on /mcp. It tells a client
// where to sign in. The scopes are what an app asks for by default; the user
// still chooses.
func Challenge(c *fiber.Ctx) string {
	params := fmt.Sprintf("resource_metadata=%q, scope=%q", origin(c)+metadataPath+mcpPath, strings.Join(scopesSupported, " "))
	if c.Get(fiber.HeaderAuthorization) != "" {
		params = `error="invalid_token", ` + params
	}
	return "Bearer " + params
}

// resourceMetadata describes /mcp (RFC 9728)
func (s *Server) resourceMetadata(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store") // depends on the address used
	return c.JSON(fiber.Map{
		"resource":                 origin(c) + mcpPath,
		"resource_name":            "Nimbus",
		"authorization_servers":    []string{origin(c)},
		"scopes_supported":         scopesSupported,
		"bearer_methods_supported": []string{"header"},
	})
}

// serverMetadata describes the authorization server (RFC 8414)
func (s *Server) serverMetadata(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	api := origin(c) + apiPath
	return c.JSON(fiber.Map{
		"issuer":                                         origin(c),
		"authorization_endpoint":                         consentPage(c),
		"token_endpoint":                                 api + "/token",
		"registration_endpoint":                          api + "/register",
		"revocation_endpoint":                            api + "/revoke",
		"scopes_supported":                               scopesSupported,
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// authorization is a request of an app that the user can answer
type authorization struct {
	client      *client
	redirectURI string
	resource    string
	challenge   string
	state       string
	issuer      string
	write       bool // the app asked to change the dashboard
}

// answer is the address that takes the user back to the app
func (a *authorization) answer(params url.Values) string {
	if a.state != "" {
		params.Set("state", a.state)
	}
	params.Set("iss", a.issuer) // RFC 9207
	return addQuery(a.redirectURI, params)
}

// requestProblem is why a request can't be answered. The page has its own text
// for each code. returnTo is only set when the app and its address are fine:
// the user may go back there with the error, but is never sent on their own.
type requestProblem struct {
	status   int
	code     string
	message  string
	returnTo string
}

func (p *requestProblem) send(c *fiber.Ctx) error {
	body := fiber.Map{"error": p.message, "code": p.code}
	if p.returnTo != "" {
		body["details"] = fiber.Map{"return_to": p.returnTo}
	}
	return c.Status(p.status).JSON(body)
}

// authorization reads and checks the request in the query string, which the
// consent page passes on as it got it
func (s *Server) authorization(c *fiber.Ctx) (*authorization, *requestProblem) {
	// Copies: Fiber reuses the memory behind c.Query, and fetching a document
	// can outlive the request
	query := func(name string) string { return strings.Clone(c.Query(name)) }
	bad := func(code, message string) *requestProblem {
		return &requestProblem{status: fiber.StatusBadRequest, code: code, message: message}
	}

	app, err := s.client(c.UserContext(), query("client_id"))
	switch {
	case errors.Is(err, errUnknownClient), errors.Is(err, errBadClientID):
		return nil, bad("unknown_app", "Unknown client_id")
	case errors.Is(err, errDocumentFetch), errors.Is(err, errBadDocument):
		// The reason stays in the log: it could tell what is on an address
		log.Printf("OAuth client metadata document: %v", err)
		return nil, bad("app_unreadable", "The app's client metadata document could not be used")
	case err != nil:
		log.Printf("OAuth client lookup failed: %v", err)
		return nil, &requestProblem{status: fiber.StatusInternalServerError, code: "server_error", message: "Failed to look up the app"}
	}

	req := &authorization{
		client:      app,
		redirectURI: query("redirect_uri"),
		resource:    origin(c) + mcpPath,
		challenge:   query("code_challenge"),
		state:       query("state"),
		issuer:      origin(c),
	}
	if !redirectAllowed(app.redirectURIs, req.redirectURI) {
		return nil, bad("redirect_mismatch", "redirect_uri is not one the app registered")
	}

	// From here on the app can be told what is wrong with its request
	refuse := func(code, description string) *requestProblem {
		problem := bad("invalid_request", description)
		problem.returnTo = req.answer(url.Values{"error": {code}, "error_description": {description}})
		return problem
	}
	if query("response_type") != "code" {
		return nil, refuse("unsupported_response_type", "response_type must be code")
	}
	if query("code_challenge_method") != "S256" || !validChallenge(req.challenge) {
		return nil, refuse("invalid_request", "PKCE with code_challenge_method S256 is required")
	}
	if resource := query("resource"); resource != "" && !sameResource(resource, req.resource) {
		return nil, refuse("invalid_target", "resource must be "+req.resource)
	}
	// Unknown scopes are ignored; the token response says what was given
	for _, scope := range strings.Fields(query("scope")) {
		req.write = req.write || scope == models.ScopeWriteDashboard
	}
	return req, nil
}

// describe tells the consent page who is asking for what
func (s *Server) describe(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	req, problem := s.authorization(c)
	if problem != nil {
		return problem.send(c)
	}
	email, _ := c.Locals("email").(string)
	back := destination(req.redirectURI)
	return c.JSON(fiber.Map{
		"app_name":    req.client.name,
		"app_host":    req.client.host,
		"return_host": back.host,
		"local":       back.local,
		// Changing is only preselected for an app that proved who it is
		"write": req.write && req.client.host != "",
		"email": email,
	})
}

// decide records the user's answer and returns where to send the browser
func (s *Server) decide(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	userID, err := handlers.RequireUserID(c)
	if err != nil {
		return err
	}
	if !fromFrontend(c) {
		return handlers.Forbidden(c, "This request did not come from Nimbus")
	}
	var answer struct {
		Approve bool `json:"approve"`
		Write   bool `json:"write"`
	}
	if err := json.Unmarshal(c.BodyRaw(), &answer); err != nil {
		return handlers.BadRequest(c, "Invalid request body")
	}

	req, problem := s.authorization(c)
	if problem != nil {
		return problem.send(c)
	}
	params := url.Values{"error": {"access_denied"}}
	if answer.Approve {
		code, err := s.approve(c.Context(), userID, req, answer.Write)
		if err != nil {
			log.Printf("Failed to store OAuth grant: %v", err)
			return handlers.InternalError(c, "Failed to connect the app")
		}
		params = url.Values{"code": {code}}
	}
	return c.JSON(fiber.Map{"redirect_to": req.answer(params)})
}

// fromFrontend keeps other sites from answering in the user's name. SameSite
// on the session cookie is not enough: another app on the same host, with
// another port, counts as the same site. JSON makes the browser ask first
// (CORS), and it always sends the Origin of a POST.
func fromFrontend(c *fiber.Ctx) bool {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return false
	}
	sender := c.Get(fiber.HeaderOrigin)
	frontend, err := url.Parse(handlers.FrontendURL())
	return sender == origin(c) || (err == nil && sender == frontend.Scheme+"://"+frontend.Host)
}

// sendTokenError answers the app the way OAuth describes
func sendTokenError(c *fiber.Ctx, err error) error {
	var problem *tokenError
	if !errors.As(err, &problem) {
		log.Printf("OAuth token request failed: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "server_error"})
	}
	status := fiber.StatusBadRequest
	switch problem.code {
	case "invalid_client":
		status = fiber.StatusUnauthorized
	case errTooManyRefreshes.code:
		status = fiber.StatusTooManyRequests
	}
	return c.Status(status).JSON(fiber.Map{"error": problem.code, "error_description": problem.description})
}

// form reads the parameters of the token and revocation endpoints. Only from
// the body: a URL ends up in logs.
func form(c *fiber.Ctx) (url.Values, error) {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationForm {
		return nil, &tokenError{"invalid_request", "The body must be application/x-www-form-urlencoded"}
	}
	values, err := url.ParseQuery(string(c.BodyRaw()))
	if err != nil {
		return nil, &tokenError{"invalid_request", "The body could not be read"}
	}
	for name, given := range values {
		if len(given) > 1 {
			return nil, &tokenError{"invalid_request", fmt.Sprintf("%.50q is given more than once", name)}
		}
	}
	return values, nil
}

func (s *Server) handleToken(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	values, err := form(c)
	if err != nil {
		return sendTokenError(c, err)
	}
	response, err := s.exchange(c.Context(), tokenRequest{
		grantType:    values.Get("grant_type"),
		clientID:     values.Get("client_id"),
		resource:     values.Get("resource"),
		code:         values.Get("code"),
		redirectURI:  values.Get("redirect_uri"),
		verifier:     values.Get("code_verifier"),
		refreshToken: values.Get("refresh_token"),
	})
	if err != nil {
		return sendTokenError(c, err)
	}
	return c.JSON(response)
}

// handleRevoke ends the connection of a token (RFC 7009). It never says
// whether the token existed.
func (s *Server) handleRevoke(c *fiber.Ctx) error {
	values, err := form(c)
	if err != nil {
		return sendTokenError(c, err)
	}
	if err := s.repo.RevokeToken(c.Context(), utils.HashAPIToken(values.Get("token"))); err != nil {
		return sendTokenError(c, err)
	}
	return c.SendStatus(fiber.StatusOK)
}

// handleRegister lets an app without a metadata document introduce itself
// (RFC 7591). Every app is a public client: it gets no secret, whatever it
// asked for.
func (s *Server) handleRegister(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	var metadata struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.Unmarshal(c.BodyRaw(), &metadata); err != nil {
		return sendTokenError(c, &tokenError{"invalid_client_metadata", "The body must be a JSON object"})
	}
	registered, err := register(metadata.ClientName, metadata.RedirectURIs)
	if err != nil {
		return sendTokenError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"client_id":                  registered.id,
		"client_id_issued_at":        s.now().Unix(),
		"client_name":                registered.name,
		"redirect_uris":              registered.redirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	})
}

// connection is a connected app on the settings page
type connection struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Host       string     `json:"host"`
	Verified   bool       `json:"verified"` // host is the app's own, not just where it was sent back to
	Write      bool       `json:"write"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (s *Server) listConnections(c *fiber.Ctx) error {
	userID, err := handlers.RequireUserID(c)
	if err != nil {
		return err
	}
	grants, err := s.repo.ListGrants(c.Context(), userID, s.now())
	if err != nil {
		log.Printf("Failed to list connected apps: %v", err)
		return handlers.InternalError(c, "Failed to list connected apps")
	}
	connections := make([]connection, 0, len(grants))
	for _, grant := range grants {
		item := connection{
			ID: grant.ID, Name: grant.ClientName, Host: destination(grant.RedirectURI).host,
			Write: slices.Contains(grant.Scopes, models.ScopeWriteDashboard), CreatedAt: grant.CreatedAt, LastUsedAt: grant.LastUsedAt,
		}
		if u, err := url.Parse(grant.ClientID); err == nil && isDocumentID(grant.ClientID) {
			item.Host, item.Verified = u.Host, true
		}
		connections = append(connections, item)
	}
	return c.JSON(connections)
}

func (s *Server) deleteConnection(c *fiber.Ctx) error {
	userID, err := handlers.RequireUserID(c)
	if err != nil {
		return err
	}
	err = s.repo.DeleteGrant(c.Context(), c.Params("id"), userID)
	if errors.Is(err, repository.ErrOAuthGrantNotFound) {
		return handlers.NotFound(c, "Connected app not found")
	}
	if err != nil {
		log.Printf("Failed to disconnect app: %v", err)
		return handlers.InternalError(c, "Failed to disconnect the app")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
