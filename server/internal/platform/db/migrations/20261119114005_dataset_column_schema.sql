ALTER TABLE dataset_columns
    ADD COLUMN IF NOT EXISTS column_schema jsonb NOT NULL DEFAULT '{}'::jsonb;
