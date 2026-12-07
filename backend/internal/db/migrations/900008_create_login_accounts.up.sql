-- Personal fork (see docs/PERSONAL.md). The accounts a user signs in to
-- their services with: a label, an email and a color each, and which
-- service uses which. No passwords. One document per user, kept as the
-- text the dashboard sends: only the page and the MCP tools read what is
-- inside. Deleting the user deletes it. Safe to run twice.
CREATE TABLE IF NOT EXISTS login_accounts (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    accounts TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
