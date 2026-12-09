-- verify.py applies this fixture to StarRocks over the MySQL protocol once its backend is up.
CREATE DATABASE IF NOT EXISTS analytics;

CREATE TABLE IF NOT EXISTS analytics.events (
    id          bigint        NOT NULL,
    occurred_at datetime      NOT NULL DEFAULT current_timestamp,
    source      varchar(64)   NOT NULL,
    payload     json          NOT NULL
)
DUPLICATE KEY (id)
DISTRIBUTED BY HASH (id) BUCKETS 1
PROPERTIES ("replication_num" = "1");

INSERT INTO analytics.events (id, source, payload)
VALUES (1, 'olap', '{"engine": "olap"}'),
       (2, 'olap', '{"engine": "olap", "row": 2}');
