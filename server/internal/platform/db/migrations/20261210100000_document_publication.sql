ALTER TABLE documents ADD COLUMN published boolean NOT NULL DEFAULT true;

-- The old editor created an empty version 1 row as soon as editing started.
WITH shells AS (
    UPDATE documents SET published = false
    WHERE version = 1 AND title = '' AND body = ''
    RETURNING id
)
DELETE FROM document_versions v USING shells
WHERE v.document_id = shells.id AND v.version = 1 AND v.title = '' AND v.body = '';
