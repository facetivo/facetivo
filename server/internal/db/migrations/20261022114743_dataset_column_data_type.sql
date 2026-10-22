-- A column now has two names for its type: the engine's, and the platform's.
--
-- `type` was the engine's word, and every reader classified it — the console by a regular
-- expression, the service by substring matching, the dialect layer by engine. The three disagreed,
-- and a name that has to be guessed at three places is a name that is wrong somewhere. Renaming it
-- to `native_type` says what it is; `data_type` carries the answer the guesses were reaching for,
-- computed once when the columns are read.
--
-- The add carries a default because the column is NOT NULL and the table may have rows: whatever is
-- there starts at `other`, the classification that promises nothing. Reading a dataset's columns
-- replaces it with what the engine reported.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = current_schema()
          AND table_name = 'dataset_columns'
          AND column_name = 'type'
    ) THEN
        ALTER TABLE dataset_columns RENAME COLUMN type TO native_type;
    END IF;
END
$$;

ALTER TABLE dataset_columns ADD COLUMN IF NOT EXISTS data_type text NOT NULL DEFAULT 'other';

-- The columns that are not a value at all: an aggregate state can be merged and counted, and
-- nothing else. They may not appear in a result, be grouped by, or be compared.
ALTER TABLE dataset_columns DROP CONSTRAINT IF EXISTS dataset_columns_state_is_not_a_dimension;
ALTER TABLE dataset_columns ADD CONSTRAINT dataset_columns_state_is_not_a_dimension
    CHECK (data_type NOT IN ('bitmap', 'hll', 'percentile')
           OR (NOT is_dimension AND NOT is_aggregatable AND NOT is_filterable AND NOT is_temporal));
