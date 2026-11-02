-- A join key is not a value being shown: it is a value being matched on. Saying that separately from
-- `is_filterable` keeps one decision from standing in for another — a column that may be compared in
-- a condition is not thereby a column whose distinct values may be enumerated by grouping over it in
-- a subquery.
ALTER TABLE dataset_columns ADD COLUMN IF NOT EXISTS is_joinable boolean NOT NULL DEFAULT false;
