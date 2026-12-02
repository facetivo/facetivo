ALTER TABLE datasets
    ADD COLUMN result_mode text NOT NULL DEFAULT 'detail' CHECK (result_mode IN ('detail', 'aggregate'));
