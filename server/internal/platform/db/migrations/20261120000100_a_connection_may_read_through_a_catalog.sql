-- A StarRocks or Doris connection can read an external catalog — a Hive or Iceberg source the
-- cluster knows about — and the catalog is part of every table's name there.
ALTER TABLE datasources
    ADD COLUMN IF NOT EXISTS catalog text NOT NULL DEFAULT '';
