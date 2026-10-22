-- A bitmap may be compared.
--
-- The check said a state may not appear in a result, be grouped by, or be compared — one rule for
-- three types that do not have one use between them. A bitmap does have a question of its own: does
-- this value belong to the set. That is what `contains` asks, and it is the only way a cohort is
-- ever asked about. Forbidding it left the type storable and unaskable.
--
-- So the rule is the same for all three except that one flag: none of them is ever a value, and only
-- the set may carry a condition. An HLL and a percentile are merged by a measure and read as a
-- number; there is nothing to compare them with.

ALTER TABLE dataset_columns DROP CONSTRAINT IF EXISTS dataset_columns_state_is_not_a_dimension;
ALTER TABLE dataset_columns ADD CONSTRAINT dataset_columns_state_is_not_a_dimension
    CHECK (data_type NOT IN ('bitmap', 'hll', 'percentile')
           OR (NOT is_dimension AND NOT is_aggregatable AND NOT is_temporal
               AND (data_type = 'bitmap' OR NOT is_filterable)));
