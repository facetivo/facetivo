-- A series was once read one bucket at a time and each bucket was kept here, so that asking the same
-- series again the next day read only the bucket that was new.
--
-- It was a cache in front of a cache: the source already prunes by partition, and an answer is
-- already kept for a minute, so the bucket loop cost a second store to invalidate and a set of
-- numbers that could disagree with a fresh read until the bucket aged out. An ask is one statement
-- again, and this table has nothing left to hold.

DROP TABLE IF EXISTS dataset_slices;
