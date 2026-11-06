-- Every dataset is a dataset: what it holds and who may read it is said by `restricted` and its
-- grants, not by which page made the row. A row that was made in a conversation and never meant to
-- be shared is removed rather than promoted, because promoting it would widen what it reaches.
DELETE FROM datasets WHERE origin = 'workbench';

ALTER TABLE datasets DROP COLUMN IF EXISTS origin;
