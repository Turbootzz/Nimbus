-- Personal fork (see docs/PERSONAL.md). How one service is checked, kept in
-- its own table so the queries on services stay as upstream wrote them. A
-- service without a row gets the default HTTP check on every cycle.
-- Safe to run twice.
CREATE TABLE IF NOT EXISTS service_checks (
    service_id UUID PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    check_type VARCHAR(10) NOT NULL DEFAULT 'http' CHECK (check_type IN ('http', 'tcp', 'dns')),
    -- tcp: host:port. dns: name@server[:port]. Empty for http.
    check_target TEXT NOT NULL DEFAULT '',
    -- Seconds between checks; 0 follows HEALTH_CHECK_INTERVAL
    interval_seconds INTEGER NOT NULL DEFAULT 0 CHECK (interval_seconds >= 0),
    -- HTTP statuses that count as online, like "200-399,401"; empty is 200-399
    accepted_codes VARCHAR(120) NOT NULL DEFAULT '',
    -- No periodic checks, so no alerts, until this moment
    maintenance_until TIMESTAMP WITH TIME ZONE,
    -- From the last HTTPS check
    cert_expires_at TIMESTAMP WITH TIME ZONE,
    last_checked_at TIMESTAMP WITH TIME ZONE
);
