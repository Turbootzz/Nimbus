-- Personal fork (docs/PERSONAL.md): twelve more tile styles for a group.
-- Upstream's check on groups.tile_style only knows cards and chips, so it is
-- replaced by one that also lists the new names. The check keeps upstream's
-- name, so a later upstream migration that drops it by name still works.
-- Safe to run twice.
DO $$
DECLARE
    old_check text;
BEGIN
    FOR old_check IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'groups'::regclass AND contype = 'c'
          AND pg_get_constraintdef(oid) LIKE '%tile_style%'
    LOOP
        EXECUTE format('ALTER TABLE groups DROP CONSTRAINT %I', old_check);
    END LOOP;
END $$;

ALTER TABLE groups ADD CONSTRAINT groups_tile_style_check CHECK (tile_style IN (
    'cards', 'chips',
    'list', 'icons', 'compact', 'monitor', 'banner', 'dock',
    'pill', 'status', 'detail', 'featured', 'table', 'actions'
));
