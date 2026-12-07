CREATE TABLE IF NOT EXISTS document_versions (
    document_id uuid NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    version bigint NOT NULL CHECK (version > 0),
    title text NOT NULL,
    body text NOT NULL,
    format text NOT NULL CHECK (format IN ('markdown', 'html')),
    created_at timestamptz NOT NULL,
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    restored_from_version bigint,
    PRIMARY KEY (document_id, version)
);

CREATE TABLE IF NOT EXISTS dashboard_versions (
    dashboard_id uuid NOT NULL REFERENCES dashboards (id) ON DELETE CASCADE,
    version bigint NOT NULL,
    name text NOT NULL,
    description text NOT NULL,
    body jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    created_by uuid,
    restored_from_version bigint,
    PRIMARY KEY (dashboard_id, version)
);

-- Start history at the current published content of assets with no snapshots.
INSERT INTO document_versions (document_id, version, title, body, format, created_at)
SELECT d.id, d.version, d.title, d.body, d.format, d.updated_at
FROM documents d
WHERE NOT EXISTS (SELECT 1 FROM document_versions v WHERE v.document_id = d.id)
ON CONFLICT (document_id, version) DO NOTHING;

INSERT INTO dashboard_versions (dashboard_id, version, name, description, body, created_at, created_by)
SELECT d.id, d.version, d.name, d.description, d.body, d.updated_at, CASE WHEN d.version = 1 THEN d.created_by END
FROM dashboards d
WHERE d.published AND NOT EXISTS (SELECT 1 FROM dashboard_versions v WHERE v.dashboard_id = d.id)
ON CONFLICT (dashboard_id, version) DO NOTHING;
