CREATE DATABASE IF NOT EXISTS analytics;

CREATE TABLE IF NOT EXISTS analytics.events
(
    id          UInt64,
    occurred_at DateTime DEFAULT now(),
    source      String,
    payload     String
)
ENGINE = MergeTree
ORDER BY id;

INSERT INTO analytics.events (id, source, payload)
VALUES (1, 'clickhouse', '{"engine": "clickhouse"}'),
       (2, 'clickhouse', '{"engine": "clickhouse", "row": 2}');
