// Package oauthserver lets AI clients sign in to /mcp with only its URL:
// Nimbus is the OAuth 2.1 authorization server for its own MCP endpoint, as
// the MCP authorization specification asks (2026-07-28). Signing in to Nimbus
// itself with Google, GitHub or OIDC is something else (services.OAuthService).
package oauthserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/repository"
	"github.com/nimbus/backend/internal/utils"
)

const (
	// Long enough for a page in between that wants a click, such as
	// my.home-assistant.io. The code works once, and only with the PKCE verifier.
	codeLifetime = 5 * time.Minute

	accessTokenLifetime = time.Hour
	// Every use gives a new refresh token, so this is 90 days without use
	refreshTokenLifetime = 90 * 24 * time.Hour
	// How long a used refresh token still works, for a response that got lost
	// or an app that refreshes twice at once
	refreshGrace = 30 * time.Second

	// Apps that registered themselves and that no user connected yet
	maxUnusedClients = 100
)

// Prefixes of what is handed out. Not utils.APITokenPrefix: the REST API must
// not take these for API tokens.
const (
	codePrefix    = "nimoauth_code_"
	accessPrefix  = "nimoauth_at_"
	refreshPrefix = "nimoauth_rt_"
)

// scopesSupported is what an app can ask for: reading, and changing the
// dashboard on top of that
var scopesSupported = []string{models.ScopeMCP, models.ScopeWriteDashboard}

// Server signs AI clients in to /mcp
type Server struct {
	repo      *repository.OAuthGrantRepository
	documents *documents
	now       func() time.Time
}

func New(repo *repository.OAuthGrantRepository) *Server {
	return &Server{
		repo:      repo,
		documents: &documents{http: newDocumentClient(nil), now: time.Now, known: make(map[string]knownDocument)},
		now:       time.Now,
	}
}

// client is an app that wants to sign in
type client struct {
	id   string
	name string
	// host is who the app says it is, proven by the document on it. Empty for
	// an app that registered itself: then nothing backs the name.
	host         string
	redirectURIs []string
}

var errUnknownClient = errors.New("unknown client")

// client finds an app by its client ID
func (s *Server) client(ctx context.Context, clientID string) (*client, error) {
	if isDocumentID(clientID) {
		return s.documents.get(ctx, clientID)
	}
	registered, err := s.repo.GetClient(ctx, clientID)
	if errors.Is(err, repository.ErrOAuthClientNotFound) {
		return nil, errUnknownClient
	}
	if err != nil {
		return nil, err
	}
	return &client{id: registered.ID, name: registered.Name, redirectURIs: registered.RedirectURIs}, nil
}

// cleanName makes the name an app gives itself safe to show: no control or
// invisible characters, which could hide or reorder the text around it
func cleanName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if !unicode.IsGraphic(r) {
			return ' '
		}
		return r
	}, name)), " ")
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	return name
}

// newToken returns a random token and what is stored of it
func newToken(prefix, kind string, expiresAt time.Time) (string, models.OAuthToken) {
	token := prefix + rand.Text() + rand.Text()
	return token, models.OAuthToken{Hash: utils.HashAPIToken(token), Kind: kind, ExpiresAt: expiresAt}
}

// approve stores the user's consent and returns the code for the app
func (s *Server) approve(ctx context.Context, userID string, req *authorization, write bool) (string, error) {
	scopes := []string{models.ScopeMCP}
	if write {
		scopes = append(scopes, models.ScopeWriteDashboard)
	}
	code, stored := newToken(codePrefix, models.OAuthCode, s.now().Add(codeLifetime))
	stored.CodeChallenge = req.challenge
	err := s.repo.CreateGrant(ctx, &models.OAuthGrant{
		UserID:      userID,
		ClientID:    req.client.id,
		ClientName:  req.client.name,
		RedirectURI: req.redirectURI,
		Resource:    req.resource,
		Scopes:      scopes,
	}, stored)
	return code, err
}

// tokenError is an answer of the token endpoint (RFC 6749, section 5.2)
type tokenError struct{ code, description string }

func (e *tokenError) Error() string { return e.code + ": " + e.description }

var errInvalidGrant = &tokenError{"invalid_grant", "The code or refresh token is unknown, expired or was used before"}

// tokenRequest is what an app sends to the token endpoint
type tokenRequest struct {
	grantType, clientID, resource string
	code, redirectURI, verifier   string
	refreshToken                  string
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// exchange trades a code or refresh token for an access token and a new
// refresh token
func (s *Server) exchange(ctx context.Context, req tokenRequest) (*tokenResponse, error) {
	// An app whose registration was cleaned up has to hear that: it then
	// registers again instead of trying the old ID for ever
	if !isDocumentID(req.clientID) {
		if _, err := s.repo.GetClient(ctx, req.clientID); errors.Is(err, repository.ErrOAuthClientNotFound) {
			return nil, &tokenError{"invalid_client", "Unknown client_id"}
		} else if err != nil {
			return nil, err
		}
	}

	now := s.now()
	ex := repository.OAuthExchange{Now: now}
	switch req.grantType {
	case "authorization_code":
		ex.Hash, ex.Kind = utils.HashAPIToken(req.code), models.OAuthCode
	case "refresh_token":
		ex.Hash, ex.Kind, ex.Grace = utils.HashAPIToken(req.refreshToken), models.OAuthRefreshToken, refreshGrace
	default:
		return nil, &tokenError{"unsupported_grant_type", "Use authorization_code or refresh_token"}
	}
	ex.Check = func(grant *models.OAuthGrant, token models.OAuthToken) error {
		if grant.ClientID != req.clientID {
			return errInvalidGrant
		}
		if req.resource != "" && !sameResource(req.resource, grant.Resource) {
			return &tokenError{"invalid_target", "resource is not the one the user allowed"}
		}
		if token.Kind == models.OAuthCode && (grant.RedirectURI != req.redirectURI || !verifyPKCE(token.CodeChallenge, req.verifier)) {
			return &tokenError{"invalid_grant", "redirect_uri or code_verifier does not match the authorization request"}
		}
		return nil
	}

	accessToken, access := newToken(accessPrefix, models.OAuthAccessToken, now.Add(accessTokenLifetime))
	refreshToken, refresh := newToken(refreshPrefix, models.OAuthRefreshToken, now.Add(refreshTokenLifetime))
	ex.Issue = []models.OAuthToken{access, refresh}

	grant, err := s.repo.Exchange(ctx, ex)
	if errors.Is(err, repository.ErrOAuthTokenInvalid) {
		return nil, errInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	return &tokenResponse{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int(accessTokenLifetime.Seconds()),
		RefreshToken: refreshToken,
		Scope:        strings.Join(grant.Scopes, " "),
	}, nil
}

// validChallenge: the S256 challenge is the base64url form of 32 bytes
func validChallenge(challenge string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	return err == nil && len(raw) == sha256.Size
}

func verifyPKCE(challenge, verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

// sameResource compares resource indicators. The scheme and host may be in
// capitals and some clients add a slash; there is only one resource here.
func sameResource(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "/"), strings.TrimSuffix(b, "/"))
}

// IsAccessToken reports whether a bearer token is one of this package
func IsAccessToken(token string) bool {
	return strings.HasPrefix(token, accessPrefix)
}

// Authenticate returns the connection behind an access token and when the
// token expires, or repository.ErrOAuthTokenInvalid. The token is only good
// for /mcp: nothing else calls this.
func (s *Server) Authenticate(ctx context.Context, accessToken string) (*models.OAuthGrant, time.Time, error) {
	return s.repo.GetByAccessToken(ctx, utils.HashAPIToken(accessToken), s.now())
}

// DeleteExpired removes expired codes and tokens, and apps nobody uses
func (s *Server) DeleteExpired(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpired(ctx, s.now())
}

// register stores an app that registers itself (RFC 7591)
func (s *Server) register(ctx context.Context, name string, redirectURIs []string) (*models.OAuthClient, error) {
	if len(redirectURIs) == 0 || len(redirectURIs) > 10 {
		return nil, &tokenError{"invalid_redirect_uri", "Between 1 and 10 redirect_uris are needed"}
	}
	for _, uri := range redirectURIs {
		if _, ok := parseRedirectURI(uri); !ok {
			return nil, &tokenError{"invalid_redirect_uri",
				fmt.Sprintf("%.200q is not allowed: use https, http to localhost, or an app scheme such as com.example.app:/", uri)}
		}
	}
	registered := &models.OAuthClient{Name: cleanName(name), RedirectURIs: slices.Clone(redirectURIs)}
	if registered.Name == "" {
		registered.Name = destination(redirectURIs[0]).host
	}
	return registered, s.repo.CreateClient(ctx, registered, maxUnusedClients)
}

// target is where a redirect URI leads, for the user to read
type target struct {
	host string // or the scheme, for an app that opens its own links
	// local: whatever program on this device listens gets the code, so the
	// address says nothing about who that is
	local bool
}

func destination(redirectURI string) target {
	u, ok := parseRedirectURI(redirectURI)
	switch {
	case !ok:
		return target{}
	case u.Scheme == "https" || u.Scheme == "http":
		return target{host: u.Host, local: isLoopback(u.Hostname())}
	default:
		return target{host: u.Scheme + "://", local: true}
	}
}
