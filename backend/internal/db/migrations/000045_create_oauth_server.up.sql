-- Sign-in for /mcp: Nimbus is the OAuth server of AI clients. This has
-- nothing to do with signing in to Nimbus with Google, GitHub or OIDC.

-- Apps that registered themselves (RFC 7591). An app that has a client ID
-- metadata document instead is not stored: its client ID is the URL of it.
CREATE TABLE IF NOT EXISTS oauth_clients (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    redirect_uris TEXT[] NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- When a user last connected it. NULL: never, so anyone may have made it
    last_used_at TIMESTAMP WITH TIME ZONE
);

-- What a user allowed one app: a row under "Connected apps"
CREATE TABLE IF NOT EXISTS oauth_grants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- URL of the metadata document, or the id of an oauth_clients row
    client_id TEXT NOT NULL,
    client_name VARCHAR(100) NOT NULL,
    redirect_uri TEXT NOT NULL,
    resource TEXT NOT NULL,
    -- Space-separated, like api_tokens.scopes
    scopes TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX IF NOT EXISTS idx_oauth_grants_user_id ON oauth_grants(user_id);
CREATE INDEX IF NOT EXISTS idx_oauth_grants_client_id ON oauth_grants(client_id);

-- Authorization codes, access tokens and refresh tokens, only as a hash. A
-- used code or refresh token stays until it expires: seeing it again means
-- somebody has a copy.
CREATE TABLE IF NOT EXISTS oauth_tokens (
    token_hash VARCHAR(64) PRIMARY KEY,
    grant_id UUID NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    kind VARCHAR(10) NOT NULL CHECK (kind IN ('code', 'access', 'refresh')),
    -- PKCE (S256), codes only
    code_challenge VARCHAR(43) NOT NULL DEFAULT '',
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    used_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX IF NOT EXISTS idx_oauth_tokens_grant_id ON oauth_tokens(grant_id);
CREATE INDEX IF NOT EXISTS idx_oauth_tokens_expires_at ON oauth_tokens(expires_at);
