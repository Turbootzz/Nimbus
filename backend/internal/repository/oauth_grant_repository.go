package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/nimbus/backend/internal/models"
)

// Sentinel errors for the OAuth server's repository
var (
	ErrOAuthClientNotFound = errors.New("oauth client not found")
	ErrOAuthGrantNotFound  = errors.New("oauth grant not found")
	// ErrOAuthTokenInvalid: unknown, expired or used before
	ErrOAuthTokenInvalid = errors.New("oauth token invalid")
)

// OAuthGrantRepository stores the apps that sign in to /mcp and their tokens
type OAuthGrantRepository struct {
	db *sql.DB
}

func NewOAuthGrantRepository(db *sql.DB) *OAuthGrantRepository {
	return &OAuthGrantRepository{db: db}
}

// CreateClient stores an app that registers itself. Anyone can do that, so
// only the newest maxUnused apps that no user ever connected are kept.
func (r *OAuthGrantRepository) CreateClient(ctx context.Context, client *models.OAuthClient, maxUnused int) error {
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO oauth_clients (name, redirect_uris) VALUES ($1, $2) RETURNING id, created_at`,
		client.Name, pq.Array(client.RedirectURIs),
	).Scan(&client.ID, &client.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to create oauth client: %w", err)
	}

	_, err = r.db.ExecContext(ctx, `
		DELETE FROM oauth_clients WHERE id IN (
			SELECT id FROM oauth_clients WHERE last_used_at IS NULL
			ORDER BY created_at DESC, id OFFSET $1
		)`, maxUnused)
	if err != nil {
		return fmt.Errorf("failed to drop unused oauth clients: %w", err)
	}
	return nil
}

// GetClient finds an app that registered itself
func (r *OAuthGrantRepository) GetClient(ctx context.Context, id string) (*models.OAuthClient, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrOAuthClientNotFound
	}
	client := &models.OAuthClient{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, name, redirect_uris, created_at FROM oauth_clients WHERE id = $1`, id,
	).Scan(&client.ID, &client.Name, pq.Array(&client.RedirectURIs), &client.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOAuthClientNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get oauth client: %w", err)
	}
	return client, nil
}

// CreateGrant stores what a user allowed an app, with the code the app trades
// for its first tokens
func (r *OAuthGrantRepository) CreateGrant(ctx context.Context, grant *models.OAuthGrant, code models.OAuthToken) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	err = tx.QueryRowContext(ctx, `
		INSERT INTO oauth_grants (user_id, client_id, client_name, redirect_uri, resource, scopes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at`,
		grant.UserID, grant.ClientID, grant.ClientName, grant.RedirectURI, grant.Resource, strings.Join(grant.Scopes, " "),
	).Scan(&grant.ID, &grant.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to create oauth grant: %w", err)
	}
	if err := insertOAuthToken(ctx, tx, grant.ID, code); err != nil {
		return err
	}
	// No row for an app with a metadata document
	if _, err := tx.ExecContext(ctx,
		`UPDATE oauth_clients SET last_used_at = CURRENT_TIMESTAMP WHERE id::text = $1`, grant.ClientID); err != nil {
		return fmt.Errorf("failed to update oauth client: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit oauth grant: %w", err)
	}
	return nil
}

func insertOAuthToken(ctx context.Context, tx *sql.Tx, grantID string, token models.OAuthToken) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO oauth_tokens (token_hash, grant_id, kind, code_challenge, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		token.Hash, grantID, token.Kind, token.CodeChallenge, token.ExpiresAt)
	if err != nil {
		return fmt.Errorf("failed to store oauth %s: %w", token.Kind, err)
	}
	return nil
}

const oauthGrantColumns = `g.id, g.user_id, g.client_id, g.client_name, g.redirect_uri, g.resource, g.scopes, g.created_at, g.last_used_at`

// scanOAuthGrant reads one row of oauthGrantColumns, and what follows into extra
func scanOAuthGrant(row rowScanner, extra ...any) (*models.OAuthGrant, error) {
	grant := &models.OAuthGrant{}
	var scopes string
	columns := []any{&grant.ID, &grant.UserID, &grant.ClientID, &grant.ClientName, &grant.RedirectURI,
		&grant.Resource, &scopes, &grant.CreatedAt, &grant.LastUsedAt}
	if err := row.Scan(append(columns, extra...)...); err != nil {
		return nil, err
	}
	grant.Scopes = strings.Fields(scopes)
	return grant, nil
}

// OAuthExchange trades a code or refresh token for new tokens
type OAuthExchange struct {
	Hash, Kind string
	Now        time.Time
	// Grace is how long after its first use the token still works, for a
	// response that got lost or two refreshes at once
	Grace time.Duration
	// Check refuses a request that does not belong to the grant or the code
	Check func(*models.OAuthGrant, models.OAuthToken) error
	// Issue is what the app gets
	Issue []models.OAuthToken
}

// Exchange uses the token up and stores the new ones. A token that was used
// before ends the grant: the app and somebody else both have it, and there is
// no telling who asks. Then, and for an unknown or expired token, it returns
// ErrOAuthTokenInvalid; an error of Check is passed on.
func (r *OAuthGrantRepository) Exchange(ctx context.Context, ex OAuthExchange) (*models.OAuthGrant, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// The grant is locked first and the token read after that, so of two
	// requests with one token the second sees what the first did
	grant, err := scanOAuthGrant(tx.QueryRowContext(ctx, `
		SELECT `+oauthGrantColumns+` FROM oauth_grants g
		WHERE g.id = (SELECT grant_id FROM oauth_tokens WHERE token_hash = $1 AND kind = $2)
		FOR UPDATE`, ex.Hash, ex.Kind))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOAuthTokenInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get oauth grant: %w", err)
	}
	token := models.OAuthToken{Hash: ex.Hash, Kind: ex.Kind}
	err = tx.QueryRowContext(ctx,
		`SELECT code_challenge, expires_at, used_at FROM oauth_tokens WHERE token_hash = $1`, ex.Hash,
	).Scan(&token.CodeChallenge, &token.ExpiresAt, &token.UsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOAuthTokenInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get oauth token: %w", err)
	}

	if err := ex.Check(grant, token); err != nil {
		return nil, err
	}
	if token.UsedAt != nil && ex.Now.Sub(*token.UsedAt) >= ex.Grace {
		if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_grants WHERE id = $1`, grant.ID); err != nil {
			return nil, fmt.Errorf("failed to end oauth grant: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("failed to commit oauth grant end: %w", err)
		}
		return nil, ErrOAuthTokenInvalid
	}
	if !ex.Now.Before(token.ExpiresAt) {
		return nil, ErrOAuthTokenInvalid
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE oauth_tokens SET used_at = COALESCE(used_at, $2) WHERE token_hash = $1`, ex.Hash, ex.Now); err != nil {
		return nil, fmt.Errorf("failed to use oauth token: %w", err)
	}
	for _, issued := range ex.Issue {
		if err := insertOAuthToken(ctx, tx, grant.ID, issued); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_grants SET last_used_at = $2 WHERE id = $1`, grant.ID, ex.Now); err != nil {
		return nil, fmt.Errorf("failed to update oauth grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit oauth tokens: %w", err)
	}
	return grant, nil
}

// GetByAccessToken returns the grant of an access token and when the token
// expires, or ErrOAuthTokenInvalid. It stamps the use, at most once a minute.
func (r *OAuthGrantRepository) GetByAccessToken(ctx context.Context, hash string, now time.Time) (*models.OAuthGrant, time.Time, error) {
	var expiresAt time.Time
	grant, err := scanOAuthGrant(r.db.QueryRowContext(ctx, `
		SELECT `+oauthGrantColumns+`, t.expires_at
		FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id
		WHERE t.token_hash = $1 AND t.kind = 'access' AND t.expires_at > $2`, hash, now), &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, ErrOAuthTokenInvalid
	}
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("failed to get oauth grant: %w", err)
	}

	if grant.LastUsedAt == nil || now.Sub(*grant.LastUsedAt) > time.Minute {
		// Best effort, like the stamp of an API token
		if _, err := r.db.ExecContext(ctx, `UPDATE oauth_grants SET last_used_at = $2 WHERE id = $1`, grant.ID, now); err != nil {
			log.Printf("Failed to update oauth grant last_used_at: %v", err)
		}
	}
	return grant, expiresAt, nil
}

// oauthGrantAlive: the app can still get an access token. Not true while its
// code is waiting to be used.
const oauthGrantAlive = `EXISTS (
	SELECT 1 FROM oauth_tokens t
	WHERE t.grant_id = g.id AND t.kind = 'refresh' AND t.used_at IS NULL AND t.expires_at > $1
)`

// ListGrants returns the apps a user has connected, newest first
func (r *OAuthGrantRepository) ListGrants(ctx context.Context, userID string, now time.Time) ([]models.OAuthGrant, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+oauthGrantColumns+` FROM oauth_grants g
		WHERE g.user_id = $2 AND `+oauthGrantAlive+`
		ORDER BY g.created_at DESC, g.id`, now, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list oauth grants: %w", err)
	}
	defer rows.Close()

	grants := []models.OAuthGrant{}
	for rows.Next() {
		grant, err := scanOAuthGrant(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan oauth grant: %w", err)
		}
		grants = append(grants, *grant)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate oauth grants: %w", err)
	}
	return grants, nil
}

// DeleteGrant disconnects an app of this user, tokens included
func (r *OAuthGrantRepository) DeleteGrant(ctx context.Context, id, userID string) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM oauth_grants WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("failed to delete oauth grant: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if deleted == 0 {
		return ErrOAuthGrantNotFound
	}
	return nil
}

// RevokeToken ends the grant of an access or refresh token. An unknown token
// is no error: it does not work either way.
func (r *OAuthGrantRepository) RevokeToken(ctx context.Context, hash string) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM oauth_grants WHERE id = (
			SELECT grant_id FROM oauth_tokens WHERE token_hash = $1 AND kind IN ('access', 'refresh')
		)`, hash)
	if err != nil {
		return fmt.Errorf("failed to revoke oauth token: %w", err)
	}
	return nil
}

// Apps that registered themselves are forgotten after a day when no user
// connected them, and after 90 days when nobody has them connected anymore:
// an app that still knows its old ID can then connect again.
const (
	oauthUnusedClientAge = 24 * time.Hour
	oauthOldClientAge    = 90 * 24 * time.Hour
)

// DeleteExpired removes expired codes and tokens, grants without a way to get
// a token, and apps nobody uses. It returns how many rows are gone.
func (r *OAuthGrantRepository) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	for _, step := range []struct {
		query string
		args  []any
	}{
		// A code that can still be used keeps its grant
		{`DELETE FROM oauth_grants g WHERE NOT ` + oauthGrantAlive + ` AND NOT EXISTS (
			SELECT 1 FROM oauth_tokens t WHERE t.grant_id = g.id AND t.kind = 'code' AND t.expires_at > $1)`, []any{now}},
		{`DELETE FROM oauth_tokens WHERE expires_at <= $1`, []any{now}},
		{`DELETE FROM oauth_clients c
			WHERE COALESCE(c.last_used_at, c.created_at) < CASE WHEN c.last_used_at IS NULL THEN $1::timestamptz ELSE $2::timestamptz END
			AND NOT EXISTS (SELECT 1 FROM oauth_grants g WHERE g.client_id = c.id::text)`,
			[]any{now.Add(-oauthUnusedClientAge), now.Add(-oauthOldClientAge)}},
	} {
		result, err := r.db.ExecContext(ctx, step.query, step.args...)
		if err != nil {
			return total, fmt.Errorf("failed to delete expired oauth rows: %w", err)
		}
		deleted, err := result.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("failed to get rows affected: %w", err)
		}
		total += deleted
	}
	return total, nil
}
