-- The key names of a map are a permission of their own: a reader allowed to look up one value is
-- not thereby allowed to learn what the keys are called. A tag map's keys can name a condition.
ALTER TABLE dataset_columns ADD COLUMN IF NOT EXISTS allow_map_keys boolean NOT NULL DEFAULT false;
