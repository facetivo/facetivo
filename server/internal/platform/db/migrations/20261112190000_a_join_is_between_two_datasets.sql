-- A join is a decision about two datasets.
--
-- What was there decided it per column: each side ticked "my key may be joined", in different rooms,
-- and the platform composed the two ticks into a permission neither side had approved. The unit is
-- the pair, so the pair is what gets recorded — once, in id order, readable from either side.
CREATE TABLE IF NOT EXISTS dataset_relations (
    low_dataset  uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    high_dataset uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (low_dataset, high_dataset),
    CONSTRAINT dataset_relations_ordered CHECK (low_dataset::text < high_dataset::text)
);

-- A dimension table is joined by everything, and asking its owner to name each fact table is asking
-- for a list nobody maintains. So a dataset may also say it is open: any dataset may be joined with
-- it without a relation of its own. One-sided — it makes this dataset reachable, not able to reach
-- others.
ALTER TABLE datasets ADD COLUMN IF NOT EXISTS open_to_join boolean NOT NULL DEFAULT false;

-- The column's own opinion goes, and the permission with it.
ALTER TABLE dataset_columns DROP COLUMN IF EXISTS is_joinable;

-- A bitmap may be counted: its size is the one statistic a set has, and `bitmap_count` and the
-- intersections need the column to declare it. An hll and a percentile are still only ever merged
-- by a measure, which is not something a column declares.
ALTER TABLE dataset_columns DROP CONSTRAINT IF EXISTS dataset_columns_state_is_not_a_dimension;
ALTER TABLE dataset_columns ADD CONSTRAINT dataset_columns_state_is_not_a_dimension
    CHECK (data_type NOT IN ('bitmap', 'hll', 'percentile')
           OR (NOT is_dimension AND NOT is_temporal
               AND (data_type = 'bitmap'
                    OR (NOT is_aggregatable AND NOT is_filterable))));
