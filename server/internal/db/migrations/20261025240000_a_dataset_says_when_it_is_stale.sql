-- How old an answer may be before it is worth recomputing, in seconds.
--
-- It is not the cache lifetime. `answer_ttl_s` says how long an answer may be served at all; this
-- says when the served answer has stopped describing now. An answer older than `refresh` is still
-- handed to whoever asked — and one refresh is started behind it, so the next reader gets a fresh
-- one without waiting for it. NULL means nobody asked, and the answer is only replaced when it
-- expires.

ALTER TABLE datasets
    ADD COLUMN IF NOT EXISTS refresh integer;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_refresh_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_refresh_check
    CHECK (refresh IS NULL OR refresh BETWEEN 1 AND 86400);
