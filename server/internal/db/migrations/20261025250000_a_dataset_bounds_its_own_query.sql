-- A dataset is the only thing that knows how expensive its own rows are: a request-level tracklog over
-- seven days is minutes of scanning, a dimension table is milliseconds. One wall clock for the whole
-- platform is either too short for the first or too generous for the second, and the failure is the
-- same either way — a page that gives up while the statement is still running, or a statement nobody
-- will ever wait for still holding a connection.
--
-- `query_timeout_ms` is that wall clock. NULL means the platform's default, which is what every row
-- written before this column existed means too.
--
-- `answer_ttl_s` is how long an answer may be served again without asking the source. Long enough and
-- a slow dataset stops being re-scanned on every refresh; one second is the shortest that still means
-- "reuse", which is what a dataset whose numbers must be this second wants. NULL is the platform's
-- default, and so is zero — a form that clears the box writes no override rather than a lifetime.
--
-- The ceiling on both is a guard against a row that would make the platform unusable rather than
-- configurable: an hour is the longest statement anybody means, and a day is the longest an answer
-- can be worth reusing.

ALTER TABLE datasets
    ADD COLUMN IF NOT EXISTS query_timeout_ms integer,
    ADD COLUMN IF NOT EXISTS answer_ttl_s integer;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_query_timeout_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_query_timeout_check
    CHECK (query_timeout_ms IS NULL OR query_timeout_ms BETWEEN 1000 AND 3600000);

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_answer_ttl_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_answer_ttl_check
    CHECK (answer_ttl_s IS NULL OR answer_ttl_s BETWEEN 1 AND 86400);
