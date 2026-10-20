-- Applied to both StarRocks and Doris by verify.py: the two speak the same
-- dialect family, so one file covers them. It has to go through the MySQL
-- protocol port rather than an init directory, because these images have no
-- hook for "run this once the backend is up".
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
