-- What an AI assistant changed over MCP, so the user can undo it. Rows are
-- kept for 7 days. changes is a list of {table, id, before, after} with whole
-- rows; before or after is missing when the row did not exist.
CREATE TABLE IF NOT EXISTS dashboard_actions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client VARCHAR(200) NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    changes JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    undone_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_dashboard_actions_user ON dashboard_actions(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_dashboard_actions_created_at ON dashboard_actions(created_at);
