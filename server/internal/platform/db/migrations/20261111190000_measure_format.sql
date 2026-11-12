ALTER TABLE dataset_measures
    ADD COLUMN IF NOT EXISTS format jsonb NOT NULL DEFAULT '{}'::jsonb;
