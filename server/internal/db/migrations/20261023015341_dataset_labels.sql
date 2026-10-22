-- A column's name is what a question says; its label is what a reader reads.
--
-- The two are not the same word and not the same language. `ordered_on` is what an expression has
-- to write and what an answer carries the value under; "下单日期" is what belongs over the column
-- in a table. Deriving one from the other is how a platform ends up with columns named
-- `order_date_i18n` and a question that has to know a display language to be written.
--
-- So a label is a map keyed by interface language, exactly as an agent's name is — same set, same
-- fallback, and `default_locale` below is the language the map is written in by default, so a
-- reader whose language has no label falls back to a real language rather than to a '*' bucket.
--
-- What is *not* localized: the dataset's own name and description. Those are a catalogue entry —
-- what an editor calls this table when they are looking for it — and a panel says what it is with
-- its own title. A dataset name is not printed over anybody's answer.
ALTER TABLE datasets ADD COLUMN IF NOT EXISTS default_locale text NOT NULL DEFAULT 'en';
ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_default_locale_chk;
ALTER TABLE datasets ADD CONSTRAINT datasets_default_locale_chk
    CHECK (default_locale IN ('en', 'zh'));

-- Empty rather than NULL: "no label" is no entries, and a map that is always present means every
-- read of it is the same read.
ALTER TABLE dataset_columns ADD COLUMN IF NOT EXISTS labels jsonb NOT NULL DEFAULT '{}'::jsonb;

-- A measure is named in an answer as often as a column is — it is what a `select` entry is when
-- somebody asks for `sum(amount)` — so it carries labels for the same reason.
ALTER TABLE dataset_measures ADD COLUMN IF NOT EXISTS labels jsonb NOT NULL DEFAULT '{}'::jsonb;
