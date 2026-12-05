-- Personal fork (see docs/PERSONAL.md). Free tags on services: a service can
-- carry several, which groups can't express. Safe to run twice.
CREATE TABLE IF NOT EXISTS service_tags (
    service_id UUID NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    tag VARCHAR(30) NOT NULL,
    PRIMARY KEY (service_id, tag)
);

CREATE INDEX IF NOT EXISTS idx_service_tags_tag ON service_tags(tag);
