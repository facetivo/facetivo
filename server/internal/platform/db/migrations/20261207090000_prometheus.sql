CREATE TABLE prometheus_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    base_url text NOT NULL,
    auth jsonb NOT NULL,
    credential bytea,
    allow_personal boolean NOT NULL,
    version bigint NOT NULL DEFAULT 1
);

CREATE TABLE prometheus_connection_groups (
    connection_id uuid NOT NULL REFERENCES prometheus_connections (id) ON DELETE CASCADE,
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    PRIMARY KEY (connection_id, group_id)
);

CREATE INDEX prometheus_connection_groups_by_group ON prometheus_connection_groups (group_id);
