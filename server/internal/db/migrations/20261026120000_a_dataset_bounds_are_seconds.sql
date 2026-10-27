-- Every bound on a dataset is in seconds except the query's wall clock, which was milliseconds, and
-- `refresh`, which did not say. One form with two units is a form that gets one of them wrong, so
-- both columns now say what they hold.
--
-- The wall clock is converted rather than recreated, and rounded up: a timeout that was 1500ms
-- becomes 2s because shortening somebody's wall clock is the one direction this must not round in.
-- `refresh` was always seconds; only its name changes.

ALTER TABLE datasets RENAME COLUMN query_timeout_ms TO query_timeout_seconds;

-- The old bound was written for milliseconds and survives the rename: 1500ms converted to 2s would
-- be rejected by "at least 1000". It goes before the values do.
ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_query_timeout_check;

UPDATE datasets
SET query_timeout_seconds = CEIL(query_timeout_seconds / 1000.0)::integer
WHERE query_timeout_seconds IS NOT NULL;

ALTER TABLE datasets
    ADD CONSTRAINT datasets_query_timeout_check
    CHECK (query_timeout_seconds IS NULL OR query_timeout_seconds BETWEEN 1 AND 3600);

ALTER TABLE datasets RENAME COLUMN refresh TO refresh_seconds;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_refresh_check;

ALTER TABLE datasets
    ADD CONSTRAINT datasets_refresh_check
    CHECK (refresh_seconds IS NULL OR refresh_seconds BETWEEN 1 AND 86400);
