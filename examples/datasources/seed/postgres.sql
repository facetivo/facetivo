-- Same shape as the other seeds: one schema, one small table, a few rows. The
-- point is not the data, it is that a connection picked in the console can be
-- followed by a query that returns something recognisable.
CREATE SCHEMA IF NOT EXISTS analytics;

CREATE TABLE IF NOT EXISTS analytics.events (
    id          bigserial PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    source      text        NOT NULL,
    payload     jsonb       NOT NULL DEFAULT '{}'::jsonb
);

INSERT INTO analytics.events (source, payload)
VALUES ('postgres', '{"engine": "postgresql"}'),
       ('postgres', '{"engine": "postgresql", "row": 2}')
ON CONFLICT DO NOTHING;
