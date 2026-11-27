-- A dataset can hold its own rows.
--
-- `physical` points at a table somebody else owns and `virtual` is a query; neither can be edited
-- here. A `table` dataset is the third case: the platform keeps the rows, a form edits them, and a
-- question inlines them into the statement it sends to the engine. Small by construction — an
-- enumeration or a mapping, not a fact table — so the rows live beside the definition rather than
-- in a store of their own.
ALTER TABLE datasets
    ALTER COLUMN datasource_id DROP NOT NULL;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_kind_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_kind_check CHECK (kind IN ('physical', 'virtual', 'table'));

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_source_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_source_check CHECK (
        (kind = 'physical' AND table_name <> '')
        OR (kind = 'virtual' AND statement <> '')
        OR (kind = 'table')
    );

ALTER TABLE datasets
    ADD COLUMN IF NOT EXISTS content jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_content_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_content_check CHECK (jsonb_typeof(content) = 'array');
