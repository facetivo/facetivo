-- A moment was one classification and is now two.
--
-- `instant` keeps a moment every clock agrees on; `datetime` keeps a reading of some clock. The
-- difference decides whether a timezone conversion is a change of spelling or a reinterpretation,
-- so it is the type's answer and not a field somebody fills in. The classification is derived when
-- a dataset's columns are read, which means rows read before this change call a `timestamptz` a
-- datetime — and a column nobody re-reads would answer a zone question as though its values were
-- readings.
--
-- Only the words that mean an instant are moved, and only for the engines that mean it: Postgres
-- keeps one as `timestamptz`, MySQL as `timestamp`, ClickHouse's `DateTime` is epoch seconds with a
-- zone of its own. StarRocks and Doris spell a reading `datetime` and have no instant at all, so
-- theirs stay where they are.
UPDATE dataset_columns c
SET data_type = 'instant'
FROM datasets d
         JOIN datasources s ON s.id = d.datasource_id
WHERE c.dataset_id = d.id
  AND c.data_type = 'datetime'
  AND ((s.engine = 'postgresql' AND lower(btrim(c.native_type)) IN
        ('timestamptz', 'timestamp with time zone'))
    OR (s.engine = 'mysql' AND lower(btrim(c.native_type)) = 'timestamp')
    OR (s.engine = 'clickhouse' AND lower(btrim(c.native_type)) LIKE 'datetime%'));
