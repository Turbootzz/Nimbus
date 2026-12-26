package models

import "time"

// Nimbus as the OAuth server of AI clients that sign in to /mcp. Signing in to
// Nimbus itself with Google, GitHub and so on is in oauth.go.

// OAuthClient is an app that registered itself (RFC 7591)
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// OAuthGrant is what a user allowed one app: a connected app
type OAuthGrant struct {
	ID          string
	UserID      string
	ClientID    string // URL of its metadata document, or the ID of an OAuthClient
	ClientName  string
	RedirectURI string
	Resource    string
	Scopes      []string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
}

// Kinds of OAuthToken
const (
	OAuthCode         = "code"
	OAuthAccessToken  = "access"
	OAuthRefreshToken = "refresh"
)

// OAuthToken is an authorization code, access token or refresh token of a
// grant. Only its hash is known.
type OAuthToken struct {
	Hash          string
	Kind          string
	CodeChallenge string // codes only
	ExpiresAt     time.Time
	UsedAt        *time.Time
}
