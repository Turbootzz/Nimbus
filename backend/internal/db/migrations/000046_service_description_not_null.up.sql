-- The description is read as text, so one NULL made the service list of its
-- board fail, and the health checks of every user (#345)
UPDATE services SET description = '' WHERE description IS NULL;

ALTER TABLE services
    ALTER COLUMN description SET DEFAULT '',
    ALTER COLUMN description SET NOT NULL;
