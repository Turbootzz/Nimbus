-- Personal fork (see docs/PERSONAL.md). The free layout of a tab: how wide
-- each of its sections is and where each tile sits. One document per
-- top-level group, kept as the text the dashboard sends: only the page reads
-- what is inside. Kept apart from groups so the queries on groups stay as
-- upstream wrote them. Deleting the group deletes its layout. Safe to run
-- twice.
CREATE TABLE IF NOT EXISTS group_layouts (
    group_id UUID PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    layout TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
