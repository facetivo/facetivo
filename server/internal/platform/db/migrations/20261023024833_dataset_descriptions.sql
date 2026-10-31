-- A column's description is authored text, so it becomes a map keyed by interface language — the
-- same shape an agent's name and description already have.
--
-- The column keeps its name. `description` holding a map is the model everywhere else in the
-- schema, and `descriptions` sitting beside `labels` would say the two are different kinds of
-- thing when they are the same kind: text a reader reads, written once per language.
--
-- The old text column held one language; it is moved into the map under the dataset's own default
-- locale, which is the language it was written in.

ALTER TABLE dataset_columns ADD COLUMN IF NOT EXISTS description_i18n jsonb NOT NULL DEFAULT '{}';
UPDATE dataset_columns c
SET description_i18n = jsonb_build_object(d.default_locale, btrim(c.description))
FROM datasets d
WHERE d.id = c.dataset_id AND btrim(c.description) <> '';
ALTER TABLE dataset_columns DROP COLUMN IF EXISTS description;
ALTER TABLE dataset_columns RENAME COLUMN description_i18n TO description;
ALTER TABLE dataset_columns ALTER COLUMN description SET DEFAULT '{}'::jsonb;

ALTER TABLE dataset_measures ADD COLUMN IF NOT EXISTS description_i18n jsonb NOT NULL DEFAULT '{}';
UPDATE dataset_measures m
SET description_i18n = jsonb_build_object(d.default_locale, btrim(m.description))
FROM datasets d
WHERE d.id = m.dataset_id AND btrim(m.description) <> '';
ALTER TABLE dataset_measures DROP COLUMN IF EXISTS description;
ALTER TABLE dataset_measures RENAME COLUMN description_i18n TO description;
ALTER TABLE dataset_measures ALTER COLUMN description SET DEFAULT '{}'::jsonb;
