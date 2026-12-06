-- Groups in a style upstream does not know go back to cards
UPDATE groups SET tile_style = 'cards' WHERE tile_style NOT IN ('cards', 'chips');
ALTER TABLE groups DROP CONSTRAINT IF EXISTS groups_tile_style_check;
ALTER TABLE groups ADD CONSTRAINT groups_tile_style_check CHECK (tile_style IN ('cards', 'chips'));
