-- Every catalogue in the workbench is read through a group: documents are filed in one, presets are
-- shared through one, and a dataset is asked inside the conversations of one. The column was the only
-- thing missing — a dataset had a person who made it and no place it belonged, so the page that lists
-- them could not say whose they were.
--
-- NULL keeps meaning what it always meant: a personal dataset, offered everywhere its reader works.
-- ON DELETE SET NULL rather than CASCADE, because disbanding a group should not delete the tables
-- somebody described — it should hand them back to the person who made them.

ALTER TABLE datasets
    ADD COLUMN IF NOT EXISTS group_id uuid REFERENCES groups (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS datasets_group_idx ON datasets (group_id) WHERE group_id IS NOT NULL;
