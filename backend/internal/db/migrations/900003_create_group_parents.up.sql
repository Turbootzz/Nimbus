-- Personal fork (see docs/PERSONAL.md). A group can sit under another group
-- of the same board, one level deep. Kept apart from groups so the queries
-- on groups stay as upstream wrote them. Deleting the parent leaves the
-- child as a top-level group. Safe to run twice.
CREATE TABLE IF NOT EXISTS group_parents (
    group_id UUID PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    parent_id UUID NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    CHECK (group_id <> parent_id)
);

CREATE INDEX IF NOT EXISTS idx_group_parents_parent ON group_parents(parent_id);
