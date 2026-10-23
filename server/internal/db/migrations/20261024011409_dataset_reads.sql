-- Reading the same thing twice should not cost the same work twice. Two tables, two time scales, one
-- idea: one is the minute, the other is the window.
--
-- A question asked twice within a minute is one question, and the answer to the first one is the
-- answer to the second: the data lives in somebody else's database and does not move that fast. This
-- is a *cache* — it expires, it is thrown away without ceremony, and nothing may depend on a row
-- being here. Snapshots, the thing that freezes numbers because a person asked for it, are a
-- different table with a different lifetime.
--
-- A bucket the clock has left behind is the other scale: it cannot change, so it is computed once and
-- kept for as long as the question still means the same thing. That is not a lifetime either — the
-- only reason to compute one again is that what it answered has changed.
--
-- Neither table has a dataset column, and that is deliberate. `question_key` is a digest of the
-- question tree *and*, for a slice, of the definitions it resolved against and the zone its days are
-- cut in. One question may read more than one dataset through a join, so a column naming "the"
-- dataset would be the same fact written twice and would still miss the second one.
CREATE TABLE IF NOT EXISTS dataset_answers (
  question_key text PRIMARY KEY,
  answer       jsonb NOT NULL,
  bytes        integer NOT NULL,
  computed_at  timestamptz NOT NULL,
  expires_at   timestamptz NOT NULL
);

-- The sweeper deletes by expiry, and a cache nobody prunes is a table that only grows.
CREATE INDEX IF NOT EXISTS dataset_answers_expiry ON dataset_answers (expires_at);

CREATE TABLE IF NOT EXISTS dataset_slices (
  question_key text NOT NULL,
  slice_start  timestamptz NOT NULL,
  columns      jsonb NOT NULL,
  rows         jsonb NOT NULL,
  computed_at  timestamptz NOT NULL,
  PRIMARY KEY (question_key, slice_start)
);

-- Read by window, and collected by age: the primary key already covers the first, so this index only
-- exists for the sweeper.
CREATE INDEX IF NOT EXISTS dataset_slices_age ON dataset_slices (computed_at);
