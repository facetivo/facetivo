-- A dataset made in the workbench is not the same thing as one an engineer described. The difference
-- is not quality, it is control: a dataset an engineer made is under the platform's care — somebody
-- may grant it to a group, and the admin pages can see it. One somebody built for themselves in a
-- conversation is theirs alone. It is never granted, never listed for anybody else, and only its
-- maker may read, change or delete it.
--
-- `origin` says which of the two a row is. Existing rows are all 'admin': everything written so far
-- was described in the console by somebody holding the capability to edit datasets.
--
-- `created_by` is who made it. It is the whole of the access rule for a 'workbench' row, so it is
-- what the listing, the reach check and the grant refusal all read.

ALTER TABLE datasets
    ADD COLUMN IF NOT EXISTS origin text NOT NULL DEFAULT 'admin',
    ADD COLUMN IF NOT EXISTS created_by uuid;

ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_origin_check;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_origin_check CHECK (origin IN ('admin', 'workbench'));

-- A workbench dataset without a maker would be one nobody can see and nobody can delete.
ALTER TABLE datasets DROP CONSTRAINT IF EXISTS datasets_workbench_has_a_maker;
ALTER TABLE datasets
    ADD CONSTRAINT datasets_workbench_has_a_maker
    CHECK (origin <> 'workbench' OR created_by IS NOT NULL);

CREATE INDEX IF NOT EXISTS datasets_created_by_idx ON datasets (created_by)
    WHERE created_by IS NOT NULL;
