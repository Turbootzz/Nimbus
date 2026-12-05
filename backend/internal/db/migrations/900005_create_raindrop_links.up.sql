-- Personal fork (see docs/PERSONAL.md). Which Raindrop bookmarks a user's
-- sync has handled. service_id is the tile the bookmark became; NULL means
-- ignored: skipped when adopting, or its tile was deleted since. A handled
-- bookmark is never added again. Safe to run twice.
CREATE TABLE IF NOT EXISTS raindrop_links (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    raindrop_id BIGINT NOT NULL,
    url TEXT NOT NULL DEFAULT '',
    service_id UUID REFERENCES services(id) ON DELETE SET NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, raindrop_id)
);
