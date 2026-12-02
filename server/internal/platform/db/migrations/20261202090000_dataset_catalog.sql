ALTER TABLE datasets ADD COLUMN catalog_name text NOT NULL DEFAULT '';
ALTER TABLE datasets ADD CONSTRAINT datasets_catalog_for_physical_source
    CHECK (catalog_name = '' OR kind = 'physical');
