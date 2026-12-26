ALTER TABLE services
    ALTER COLUMN description DROP NOT NULL,
    ALTER COLUMN description DROP DEFAULT;
