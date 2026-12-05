-- Personal fork (see docs/PERSONAL.md). The GitHub repository of the app
-- behind a service, and the newest release seen there. Safe to run twice.
CREATE TABLE IF NOT EXISTS service_releases (
    service_id UUID PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    -- owner/name
    repo VARCHAR(140) NOT NULL,
    latest_version VARCHAR(80) NOT NULL DEFAULT '',
    latest_url TEXT NOT NULL DEFAULT '',
    -- The version the user has acknowledged; an update shows while it differs
    seen_version VARCHAR(80) NOT NULL DEFAULT '',
    checked_at TIMESTAMP WITH TIME ZONE,
    last_error TEXT NOT NULL DEFAULT ''
);
