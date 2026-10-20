CREATE TABLE IF NOT EXISTS analytics.events (
    id          bigint unsigned NOT NULL AUTO_INCREMENT,
    occurred_at datetime      NOT NULL DEFAULT CURRENT_TIMESTAMP,
    source      varchar(64)   NOT NULL,
    payload     json          NOT NULL,
    PRIMARY KEY (id)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

INSERT INTO analytics.events (source, payload)
VALUES ('mysql', '{"engine": "mysql"}'),
       ('mysql', '{"engine": "mysql", "row": 2}');
